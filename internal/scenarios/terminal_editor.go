package scenarios

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"pizduk/internal/adapters"
	"pizduk/internal/core"
)

const microEditorPath = "/usr/bin/micro"

type editorAlternative struct {
	Mode, Value string
	HasMicro    bool
}

func configureSystemEditor(ctx core.Context, enable bool, clipboardPackages []string) (bool, string, error) {
	statePath := filepath.Join(ctx.Env.DataDir, "terminal-editor.json")
	var original *editorAlternative
	if body, err := os.ReadFile(statePath); err == nil {
		original = &editorAlternative{}
		if err := json.Unmarshal(body, original); err != nil || !validEditorSelection(*original) {
			return false, "", fmt.Errorf("invalid editor rollback state: %s", statePath)
		}
	} else if !os.IsNotExist(err) {
		return false, "", err
	}
	current, err := queryEditorAlternative(ctx)
	if err != nil {
		return false, "", err
	}
	if !enable && original == nil {
		return false, current.Value, nil
	}
	if !enable {
		if original.Value == "" && len(missingTerminalPackages([]string{"nano"})) != 0 {
			if err := installTerminalPackages(ctx, []string{"nano"}); err != nil {
				return false, "", err
			}
		}
		// Preserve an editor explicitly chosen by the operator after enabling Micro.
		target := *original
		if current.Mode == "manual" && current.Value != microEditorPath {
			target.Mode, target.Value = current.Mode, current.Value
		}
		if err := restoreEditorAlternative(ctx, target); err != nil {
			return false, "", err
		}
		restored, err := queryEditorAlternative(ctx)
		if err != nil {
			return false, "", err
		}
		return true, restored.Value, os.Remove(statePath)
	}

	first := original == nil
	if first {
		body, err := json.Marshal(current)
		if err != nil {
			return false, "", err
		}
		if err := atomicWrite(statePath, body, 0600); err != nil {
			return false, "", err
		}
	}
	packages := missingTerminalPackages(append([]string{"micro"}, clipboardPackages...))
	if err := activateMicro(ctx, packages); err != nil {
		rollbackErr := restoreEditorAlternative(ctx, current)
		if rollbackErr == nil && first {
			rollbackErr = os.Remove(statePath)
		}
		return false, "", errors.Join(err, rollbackErr)
	}
	return first || len(packages) != 0 || current.Mode != "manual" || current.Value != microEditorPath, microEditorPath, nil
}

func validEditorSelection(state editorAlternative) bool {
	return (state.Mode == "" && state.Value == "" && !state.HasMicro) ||
		((state.Mode == "auto" || state.Mode == "manual") && filepath.IsAbs(state.Value))
}

func queryEditorAlternative(ctx core.Context) (editorAlternative, error) {
	var state editorAlternative
	run := adapters.RunWithEnvTimeout(adapters.WithCommandOutput(ctx, io.Discard), map[string]string{"LC_ALL": "C"}, 30*time.Second, "update-alternatives", "--query", "editor")
	if run.ExitCode != 0 {
		if run.ExitCode == 2 && strings.Contains(run.Stderr, "no alternatives for editor") {
			return state, nil
		}
		return state, fmt.Errorf("inspect system editor: %s", commandResultMessage(run))
	}
	for _, line := range strings.Split(run.Stdout, "\n") {
		field, value, ok := strings.Cut(line, ": ")
		if !ok {
			continue
		}
		switch field {
		case "Status":
			state.Mode = strings.TrimSpace(value)
		case "Value":
			state.Value = strings.TrimSpace(value)
		case "Alternative":
			state.HasMicro = state.HasMicro || strings.TrimSpace(value) == microEditorPath
		}
	}
	if !validEditorSelection(state) || state.Mode == "" {
		return state, errors.New("system editor alternatives returned an incomplete selection")
	}
	return state, nil
}

func restoreEditorAlternative(ctx core.Context, previous editorAlternative) error {
	current, err := queryEditorAlternative(ctx)
	if err != nil {
		return err
	}
	if current.HasMicro && !previous.HasMicro {
		if err := changeEditorAlternative(ctx, "--remove", "editor", microEditorPath); err != nil {
			return err
		}
		current, err = queryEditorAlternative(ctx)
		if err != nil {
			return err
		}
	}
	if current.Mode == "" {
		return nil
	}
	if previous.Mode == "manual" {
		if current.Mode == previous.Mode && current.Value == previous.Value {
			return nil
		}
		return changeEditorAlternative(ctx, "--set", "editor", previous.Value)
	}
	if current.Mode == "auto" {
		return nil
	}
	return changeEditorAlternative(ctx, "--auto", "editor")
}

func activateMicro(ctx core.Context, packages []string) error {
	if err := installTerminalPackages(ctx, packages); err != nil {
		return err
	}
	if check := adapters.Run(ctx, microEditorPath, "-version"); check.ExitCode != 0 {
		return fmt.Errorf("verify Micro: %s", commandResultMessage(check))
	}
	current, err := queryEditorAlternative(ctx)
	if err != nil {
		return err
	}
	if !current.HasMicro {
		if err := changeEditorAlternative(ctx, "--install", "/usr/bin/editor", "editor", microEditorPath, "10"); err != nil {
			return err
		}
	}
	if current.Mode != "manual" || current.Value != microEditorPath {
		if err := changeEditorAlternative(ctx, "--set", "editor", microEditorPath); err != nil {
			return err
		}
	}
	path, err := filepath.EvalSymlinks(hostPath(ctx.Env, "/usr/bin/editor"))
	if err != nil || path != microEditorPath {
		return errors.New("the system editor does not resolve to Micro")
	}
	return nil
}

func changeEditorAlternative(ctx core.Context, args ...string) error {
	if run := runEditorAlternatives(ctx, args...); run.ExitCode != 0 {
		return fmt.Errorf("update system editor: %s", commandResultMessage(run))
	}
	return nil
}

func runEditorAlternatives(ctx core.Context, args ...string) adapters.CommandResult {
	return adapters.RunWithEnvTimeout(ctx, map[string]string{"LC_ALL": "C"}, 30*time.Second, "update-alternatives", args...)
}

func missingTerminalPackages(packages []string) []string {
	var missing []string
	for _, name := range packages {
		program := name
		if name == "wl-clipboard" {
			program = "wl-copy"
		}
		if _, err := os.Stat(filepath.Join("/usr/bin", program)); err != nil {
			missing = append(missing, name)
		}
	}
	return missing
}

func installTerminalPackages(ctx core.Context, packages []string) error {
	if len(packages) == 0 {
		return nil
	}
	if run := runApt(ctx, "update"); run.ExitCode != 0 {
		return fmt.Errorf("refresh Ubuntu packages: %s", commandResultMessage(run))
	}
	for _, name := range packages {
		candidate := adapters.RunWithEnvTimeout(ctx, map[string]string{"LC_ALL": "C"}, 30*time.Second, "apt-cache", "policy", name)
		if candidate.ExitCode != 0 {
			return fmt.Errorf("inspect the Ubuntu package %s: %s", name, commandResultMessage(candidate))
		}
		if !strings.Contains(candidate.Stdout, "Candidate:") || strings.Contains(candidate.Stdout, "Candidate: (none)") {
			return installTerminalPackagesFromUbuntu(ctx, packages)
		}
	}
	return terminalAPTInstall(ctx, nil, packages)
}

func terminalAPTInstall(ctx core.Context, options, packages []string) error {
	args := append(options, "install", "-y", "--no-install-recommends")
	if run := runApt(ctx, append(args, packages...)...); run.ExitCode != 0 {
		return fmt.Errorf("install terminal packages: %s", commandResultMessage(run))
	}
	return nil
}

func installTerminalPackagesFromUbuntu(ctx core.Context, packages []string) error {
	const keyring = "/usr/share/keyrings/ubuntu-archive-keyring.gpg"
	if info, err := os.Stat(keyring); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("the Ubuntu archive keyring is unavailable at %s", keyring)
	}
	codename := osReleaseValue("/etc/os-release", "VERSION_CODENAME")
	if codename == "" || strings.IndexFunc(codename, func(ch rune) bool { return ch < 'a' || ch > 'z' }) >= 0 {
		return errors.New("could not determine the Ubuntu archive suite")
	}
	if _, err := os.Stat("/etc/ssl/certs/ca-certificates.crt"); os.IsNotExist(err) {
		if err := terminalAPTInstall(ctx, nil, []string{"ca-certificates"}); err != nil {
			return err
		}
	}
	// Older software-properties releases cannot enable Universe in all deb822
	// configurations. Use signed Ubuntu sources for just this APT transaction.
	directory, err := os.MkdirTemp("", "pizduk-ubuntu-apt-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(directory)
	if err := os.Chmod(directory, 0755); err != nil {
		return err
	}
	sources, lists := filepath.Join(directory, "sources.d"), filepath.Join(directory, "lists")
	for _, path := range []string{sources, lists} {
		if err := os.Mkdir(path, 0755); err != nil {
			return err
		}
	}
	archive, security := "https://archive.ubuntu.com/ubuntu", "https://security.ubuntu.com/ubuntu"
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "386" {
		archive, security = "https://ports.ubuntu.com/ubuntu-ports", "https://ports.ubuntu.com/ubuntu-ports"
	}
	const stanza = "Types: deb\nURIs: %s\nSuites: %s\nComponents: main universe\nSigned-By: %s\n"
	body := fmt.Sprintf(stanza, archive, codename+" "+codename+"-updates", keyring) + "\n" +
		fmt.Sprintf(stanza, security, codename+"-security", keyring)
	file := filepath.Join(sources, "ubuntu.sources")
	if err := os.WriteFile(file, []byte(body), 0644); err != nil {
		return err
	}
	options := []string{"-o", "Dir::Etc::sourcelist=/dev/null", "-o", "Dir::Etc::sourceparts=" + sources, "-o", "Dir::State::Lists=" + lists}
	if run := runApt(ctx, append(options, "update")...); run.ExitCode != 0 {
		return fmt.Errorf("refresh Ubuntu Universe: %s", commandResultMessage(run))
	}
	return terminalAPTInstall(ctx, options, packages)
}

func terminalEditor() string {
	for _, command := range []string{"editor", "micro", "nano"} {
		if adapters.CommandExists(command) {
			return command
		}
	}
	return ""
}

func terminalEditorPackage(ctx core.Context) string {
	if path, err := filepath.EvalSymlinks(hostPath(ctx.Env, "/usr/bin/editor")); err == nil && filepath.Base(path) == "micro" {
		return "micro"
	}
	return "nano"
}
