package terminalconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
)

// Options describe settings for the account executing the worker.
type Options struct {
	Feature, Clipboard, ConfigHome, MicroConfig string
	Enable                                      bool
}

type fileState struct {
	Exists bool
	Mode   os.FileMode
	Body   []byte
}

type Change struct {
	Path          string
	Before, After fileState
}

type Work struct {
	Operation string
	Options   Options
	Changes   []Change
}

type paths struct {
	rc, login, settings, state, backups string
	loginFiles                          []string
}

func Run(ctx context.Context, work Work) ([]Change, error) {
	account, err := user.Current()
	if err != nil {
		return nil, err
	}
	p, err := userPaths(account.HomeDir, work.Options)
	if err != nil {
		return nil, err
	}
	switch work.Operation {
	case "plan":
		return p.plan(ctx, work.Options)
	case "apply", "undo":
		changes := work.Changes
		if work.Operation == "undo" {
			changes = reverse(changes)
		}
		return nil, p.apply(changes, work.Operation == "apply")
	default:
		return nil, errors.New("unknown terminal configuration operation")
	}
}

// Serve runs the same file operations after the CLI drops to the target UID.
func Serve(ctx context.Context, input io.Reader, output io.Writer) error {
	decoder := json.NewDecoder(io.LimitReader(input, 24<<20))
	decoder.DisallowUnknownFields()
	var work Work
	if err := decoder.Decode(&work); err != nil {
		return err
	}
	changes, err := Run(ctx, work)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(changes)
}

func userPaths(home string, options Options) (paths, error) {
	config := options.ConfigHome
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	micro := options.MicroConfig
	if micro == "" {
		micro = filepath.Join(config, "micro")
	}
	if !filepath.IsAbs(home) || !filepath.IsAbs(config) || !filepath.IsAbs(micro) {
		return paths{}, errors.New("terminal configuration directories must be absolute")
	}
	micro = filepath.Clean(micro)
	stateDir := filepath.Join(home, ".local", "state", "pizduk")
	p := paths{
		rc:         filepath.Join(home, ".bashrc"),
		settings:   filepath.Join(micro, "settings.json"),
		state:      filepath.Join(stateDir, "micro-clipboard.json"),
		backups:    filepath.Join(stateDir, "terminal-backups"),
		loginFiles: []string{filepath.Join(home, ".bash_profile"), filepath.Join(home, ".bash_login"), filepath.Join(home, ".profile")},
	}
	if options.Feature == "editor" {
		if _, record, err := p.readClipboardRecord(); err != nil {
			return paths{}, err
		} else if record.SettingsPath != "" {
			p.settings = record.SettingsPath
		}
	}
	p.login = p.loginFiles[len(p.loginFiles)-1]
	for _, name := range p.loginFiles {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			p.login = name
			break
		}
	}
	return p, nil
}

func (p paths) plan(ctx context.Context, options Options) ([]Change, error) {
	body, err := bashBlock(options.Feature)
	if err != nil {
		return nil, err
	}
	var changes []Change
	for _, path := range append([]string{p.rc}, p.loginFiles...) {
		before, err := readFile(path, 0644)
		if err != nil {
			return nil, err
		}
		add := options.Enable && (path == p.rc || path == p.login)
		after, err := updateBlock(before, options.Feature, body, add)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if !same(before, after) {
			if after.Exists {
				command := exec.CommandContext(ctx, "/bin/bash", "--noprofile", "--norc", "-n")
				command.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
				command.Stdin = bytes.NewReader(after.Body)
				if err := command.Run(); err != nil {
					return nil, fmt.Errorf("%s: Bash syntax validation failed: %w", path, err)
				}
			}
			changes = append(changes, Change{path, before, after})
		}
	}
	if options.Feature == "editor" {
		clipboard, err := p.planClipboard(options.Enable, options.Clipboard)
		if err != nil {
			return nil, err
		}
		changes = append(changes, clipboard...)
	}
	return changes, nil
}

func readFile(path string, newMode os.FileMode) (fileState, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return fileState{Mode: newMode}, nil
	}
	if err != nil {
		return fileState{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return fileState{}, fmt.Errorf("expected a regular configuration file up to 2 MiB: %s", path)
	}
	body, err := os.ReadFile(path)
	return fileState{true, info.Mode().Perm(), body}, err
}

func same(left, right fileState) bool {
	return left.Exists == right.Exists && (!left.Exists || (left.Mode == right.Mode && bytes.Equal(left.Body, right.Body)))
}

func reverse(changes []Change) []Change {
	reversed := make([]Change, 0, len(changes))
	for i := len(changes) - 1; i >= 0; i-- {
		c := changes[i]
		reversed = append(reversed, Change{c.Path, c.After, c.Before})
	}
	return reversed
}

func (p paths) apply(changes []Change, backup bool) error {
	allowed := append([]string{p.rc, p.settings, p.state}, p.loginFiles...)
	for _, change := range changes {
		valid := false
		for _, path := range allowed {
			if change.Path == path {
				valid = true
				break
			}
		}
		if !valid {
			return fmt.Errorf("unexpected terminal configuration path %s", change.Path)
		}
		if err := checkCurrent(change); err != nil {
			return err
		}
	}
	if backup {
		for _, change := range changes {
			if change.Before.Exists {
				if err := p.backup(change); err != nil {
					return err
				}
			}
		}
	}
	for i, change := range changes {
		err := checkCurrent(change)
		if err == nil {
			err = writeState(change.Path, change.After)
		}
		if err != nil {
			for _, undo := range reverse(changes[:i]) {
				if checkErr := checkCurrent(undo); checkErr != nil {
					err = errors.Join(err, checkErr)
				} else {
					err = errors.Join(err, writeState(undo.Path, undo.After))
				}
			}
			return err
		}
	}
	return nil
}

func checkCurrent(change Change) error {
	actual, err := readFile(change.Path, change.Before.Mode)
	if err != nil {
		return err
	}
	if !same(actual, change.Before) {
		return fmt.Errorf("configuration changed during execution: %s", change.Path)
	}
	return nil
}

func (p paths) backup(change Change) error {
	if err := os.MkdirAll(p.backups, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(p.backups, strings.TrimPrefix(filepath.Base(change.Path), ".")+"-*.backup")
	if err != nil {
		return err
	}
	_, err = file.Write(change.Before.Body)
	return errors.Join(err, file.Sync(), file.Close())
}

func writeState(path string, state fileState) error {
	if !state.Exists {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".pizduk-terminal-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(state.Mode.Perm()); err != nil {
		_ = file.Close()
		return err
	}
	_, err = file.Write(state.Body)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
