package scenarios

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"

	"pizduk/internal/core"
)

var sshKeyAddSteps = []core.StepSpec{
	{ID: "account", Name: "Find the local account and validate the public key"},
	{ID: "write", Name: "Update authorized_keys with secure permissions"},
}

type sshAccount struct {
	name, home, shell string
	uid, gid          int
}

func sshAccounts(env core.Environment) ([]sshAccount, error) {
	body, err := os.ReadFile(hostPath(env, "/etc/passwd"))
	if err != nil {
		return nil, err
	}
	var accounts []sshAccount
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) != 7 || fields[0] == "" || strings.HasPrefix(fields[0], "-") ||
			strings.ContainsAny(fields[0], ",= \t\r\n\x00") {
			continue
		}
		uid, uidErr := strconv.Atoi(fields[2])
		gid, gidErr := strconv.Atoi(fields[3])
		if uidErr == nil && gidErr == nil && uid >= 0 && gid >= 0 {
			accounts = append(accounts, sshAccount{fields[0], fields[5], fields[6], uid, gid})
		}
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].name < accounts[j].name })
	return accounts, nil
}

func (a sshAccount) loginShell(env core.Environment) bool {
	shell := a.shell
	if shell == "" {
		shell = "/bin/sh"
	}
	switch filepath.Base(shell) {
	case "nologin", "false", "sync", "shutdown", "halt":
		return false
	}
	info, err := os.Stat(hostPath(env, shell))
	return filepath.IsAbs(shell) && err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}

func userSSHKeyAdd(ctx core.Context, req core.Request, inputs map[string]interface{}) core.Result {
	if failure := requireLinuxRoot("SSH_KEY_PRECHECK_FAILED"); failure != nil {
		return *failure
	}
	accounts, err := sshAccounts(ctx.Env)
	if err != nil {
		return failed("SSH_KEY_ACCOUNTS_FAILED", err.Error(), core.ExitPrecheckFailed)
	}
	names := make([]string, 0, len(accounts))
	username, _ := inputs["username"].(string)
	var selected *sshAccount
	for i := range accounts {
		account := &accounts[i]
		home := hostPath(ctx.Env, account.home)
		info, err := os.Lstat(home)
		if filepath.IsAbs(account.home) && filepath.Clean(account.home) != "/" &&
			account.loginShell(ctx.Env) && err == nil && info.IsDir() && ownedSSHPath(info, account.uid) {
			names = append(names, account.name)
			if username == account.name {
				selected = account
			}
		}
	}
	if username == "" && len(names) != 0 {
		return sshInput("username", "Choose a local user:", core.InputChoice, names)
	}
	if selected == nil {
		return failed("SSH_KEY_ACCOUNT_NOT_FOUND", "Select an existing local login account with a usable home directory", core.ExitPrecheckFailed)
	}
	value, _ := inputs["public_key"].(string)
	if value == "" {
		return sshInput("public_key", "Paste one OpenSSH public key:", core.InputString, nil)
	}
	line := strings.TrimSpace(value)
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) != 0 || len(rest) != 0 || len(line) > 4096 || strings.ContainsAny(line, "\r\n\x00") ||
		strings.Fields(line)[0] != key.Type() {
		return failed("SSH_PUBLIC_KEY_INVALID", "Enter one OpenSSH public key without authorized_keys options", core.ExitInvalidCommand)
	}
	if _, certificate := key.(*ssh.Certificate); certificate {
		return failed("SSH_PUBLIC_KEY_INVALID", "Enter a public key suitable for direct authorization", core.ExitInvalidCommand)
	}
	data := map[string]interface{}{"username": selected.name, "fingerprint": ssh.FingerprintSHA256(key)}
	if req.Test {
		return planned("SSH public key would be added", sshKeyAddSteps, data)
	}
	core.ReportProgress(ctx, core.Progress{Stage: "Update authorized_keys"})
	changed, err := addAuthorizedKey(ctx.Env, *selected, key, line)
	if err != nil {
		return failed("SSH_KEY_WRITE_FAILED", err.Error(), core.ExitGeneralFailure)
	}
	message := "SSH public key already authorized"
	if changed {
		message = "SSH authorized_keys updated"
	}
	return success(message, changed, data)
}

func sshInput(name, prompt string, kind core.InputType, values []string) core.Result {
	return core.Result{
		Status: core.StatusInputRequired, ExitCode: core.ExitInputRequired,
		Fields: []core.FieldRequirement{{Name: name, Prompt: prompt, Type: kind, Required: true, Values: values}},
	}
}

func ownedSSHPath(info os.FileInfo, uid int) bool {
	owner, ok := info.Sys().(*syscall.Stat_t)
	return ok && (int(owner.Uid) == uid || owner.Uid == 0) && info.Mode().Perm()&0022 == 0
}

func addAuthorizedKey(env core.Environment, account sshAccount, key ssh.PublicKey, line string) (bool, error) {
	home := hostPath(env, account.home)
	// Root must never follow a symlink or a user-writable ancestor to a different home.
	for dir := filepath.Dir(home); ; dir = filepath.Dir(dir) {
		if env.HostRoot != "" && env.HostRoot != "/" && dir == filepath.Clean(env.HostRoot) {
			break
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || !ownedSSHPath(info, 0) {
			return false, fmt.Errorf("unsafe home ancestor %s", dir)
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	const directoryFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_NOFOLLOW
	homeFD, err := unix.Open(home, directoryFlags, 0)
	if err != nil {
		return false, err
	}
	homeDir := os.NewFile(uintptr(homeFD), home)
	defer homeDir.Close()
	if info, err := homeDir.Stat(); err != nil || !ownedSSHPath(info, account.uid) {
		return false, fmt.Errorf("unsafe home directory %s", home)
	}
	sshFD, err := unix.Openat(homeFD, ".ssh", directoryFlags, 0)
	if errors.Is(err, unix.ENOENT) {
		if err := unix.Mkdirat(homeFD, ".ssh", 0700); err != nil && !errors.Is(err, unix.EEXIST) {
			return false, err
		}
		sshFD, err = unix.Openat(homeFD, ".ssh", directoryFlags, 0)
	}
	if err != nil {
		return false, err
	}
	sshDir := os.NewFile(uintptr(sshFD), ".ssh")
	defer sshDir.Close()
	dirInfo, err := sshDir.Stat()
	if err != nil || !ownedSSHPath(dirInfo, account.uid) {
		return false, fmt.Errorf("unsafe .ssh directory for %s", account.name)
	}
	const fileName = "authorized_keys"
	original, info, err := readAuthorizedKeys(sshFD, fileName, account.uid, false)
	if err != nil && !errors.Is(err, unix.ENOENT) {
		return false, err
	}
	wanted := key.Marshal()
	duplicate := false
	for _, existing := range bytes.Split(original, []byte{'\n'}) {
		found, _, _, _, err := ssh.ParseAuthorizedKey(existing)
		if err == nil && bytes.Equal(found.Marshal(), wanted) {
			duplicate = true
			break
		}
	}
	var dirOwner unix.Stat_t
	if err := unix.Fstat(sshFD, &dirOwner); err != nil {
		return false, err
	}
	dirChanged := int(dirOwner.Uid) != account.uid || int(dirOwner.Gid) != account.gid || dirInfo.Mode().Perm() != 0700
	if dirChanged {
		if err := sshDir.Chown(account.uid, account.gid); err != nil {
			return false, err
		}
		if err := sshDir.Chmod(0700); err != nil {
			return false, err
		}
	}
	if duplicate && info != nil {
		owner := info.Sys().(*syscall.Stat_t)
		if int(owner.Uid) == account.uid && int(owner.Gid) == account.gid && info.Mode().Perm() == 0600 {
			return dirChanged, nil
		}
	}
	body := bytes.Clone(original)
	if !duplicate {
		if len(body) != 0 && body[len(body)-1] != '\n' {
			body = append(body, '\n')
		}
		body = append(body, line...)
		body = append(body, '\n')
	}
	return true, replaceAuthorizedKeys(sshFD, fileName, original, info, body, account)
}

func readAuthorizedKeys(dirFD int, name string, uid int, strict bool) ([]byte, os.FileInfo, error) {
	fd, err := unix.Openat(dirFD, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	owner := info.Sys().(*syscall.Stat_t)
	const limit = 4 << 20
	if !info.Mode().IsRegular() || info.Size() > limit || (int(owner.Uid) != uid && owner.Uid != 0) ||
		(strict && !ownedSSHPath(info, uid)) {
		return nil, nil, fmt.Errorf("unsafe authorized keys file %s", name)
	}
	body, err := io.ReadAll(io.LimitReader(file, limit+1))
	if len(body) > limit {
		return nil, nil, fmt.Errorf("authorized keys file %s is too large", name)
	}
	return body, info, err
}

func replaceAuthorizedKeys(dirFD int, name string, original []byte, info os.FileInfo, body []byte, account sshAccount) error {
	temp := ".pizduk-" + core.NewRequestID()
	fd, err := unix.Openat(dirFD, temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(dirFD, temp, 0)
	file := os.NewFile(uintptr(fd), temp)
	defer file.Close()
	if err := file.Chown(account.uid, account.gid); err != nil {
		return err
	}
	if _, err := file.Write(body); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	current, currentInfo, err := readAuthorizedKeys(dirFD, name, account.uid, false)
	if info == nil && errors.Is(err, unix.ENOENT) {
		return unix.Renameat2(dirFD, temp, dirFD, name, unix.RENAME_NOREPLACE)
	}
	if err != nil || info == nil || !os.SameFile(info, currentInfo) || !bytes.Equal(original, current) {
		return errors.New("authorized_keys changed during the operation")
	}
	return unix.Renameat(dirFD, temp, dirFD, name)
}
