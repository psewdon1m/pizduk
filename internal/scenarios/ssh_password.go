package scenarios

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"pizduk/internal/adapters"
	"pizduk/internal/core"
)

const passwordOffHeader = "# Managed by Pizduk: SSH password authentication\nPasswordAuthentication no\nKbdInteractiveAuthentication no\n\n"

var sshPasswordOffSteps = []core.StepSpec{
	{ID: "access", Name: "Verify an administrator has a usable SSH key"},
	{ID: "configure", Name: "Validate and back up the SSH server configuration"},
	{ID: "reload", Name: "Disable password authentication and reload SSH"},
}

func sshPasswordOff(ctx core.Context, req core.Request, _ map[string]interface{}) core.Result {
	if req.Test {
		return planned("SSH password and keyboard-interactive authentication would be disabled", sshPasswordOffSteps, nil)
	}
	if failure := requireLinuxRoot("SSH_PASSWORD_PRECHECK_FAILED"); failure != nil {
		return *failure
	}
	config := hostPath(ctx.Env, sshConfigPath)
	info, err := os.Lstat(config)
	if err != nil || !info.Mode().IsRegular() || !ownedSSHPath(info, 0) {
		return failed("SSH_CONFIG_UNSAFE", "sshd_config must be a regular, root-owned configuration file", core.ExitPrecheckFailed)
	}
	if err := checkSSHService(ctx); err != nil {
		return failed("SSH_SERVICE_UNSUPPORTED", err.Error(), core.ExitPrecheckFailed)
	}
	core.ReportProgress(ctx, core.Progress{Stage: "Check the effective SSH configuration"})
	original, err := os.ReadFile(config)
	if err != nil {
		return failed("SSH_CONFIG_READ_FAILED", err.Error(), core.ExitPrecheckFailed)
	}
	policy, err := scanSSHPolicy(config, filepath.Dir(config))
	if err != nil {
		return failed("SSH_CONFIG_UNSUPPORTED", err.Error(), core.ExitPrecheckFailed)
	}
	if policy.passwordOverride || policy.connectionSpecific {
		return failed("SSH_CONFIG_UNSUPPORTED", "Review SSH Match rules that enable passwords or make login depend on the connection", core.ExitPrecheckFailed)
	}
	settings, err := sshdSettings(ctx, config, "")
	if err != nil {
		return failed("SSH_CONFIG_INVALID", err.Error(), core.ExitPrecheckFailed)
	}
	alreadyOff := sshPasswordsOff(settings)
	candidate := original
	if !alreadyOff {
		candidate = append([]byte(passwordOffHeader), original...)
	}
	group := int(info.Sys().(*syscall.Stat_t).Gid)
	stage, err := sshConfigTemp(filepath.Dir(config), candidate, info.Mode().Perm(), group)
	if err != nil {
		return failed("SSH_CONFIG_STAGE_FAILED", err.Error(), core.ExitGeneralFailure)
	}
	defer os.Remove(stage)
	if _, err := sshdOutput(ctx, "-t", "-f", stage); err != nil {
		return failed("SSH_CONFIG_INVALID", err.Error(), core.ExitPrecheckFailed)
	}
	staged, err := sshdSettings(ctx, stage, "")
	if err != nil || !sshPasswordsOff(staged) {
		return failed("SSH_PASSWORD_STILL_ENABLED", "OpenSSH did not validate both authentication methods as disabled", core.ExitVerificationFailed)
	}
	core.ReportProgress(ctx, core.Progress{Stage: "Check public keys for administrator accounts"})
	admin, err := sshAdminWithKey(ctx, stage)
	if err != nil {
		return failed("SSH_ADMIN_KEY_CHECK_FAILED", err.Error(), core.ExitPrecheckFailed)
	}
	if admin == "" {
		return failed("SSH_ADMIN_KEY_REQUIRED", "Add a usable SSH public key to a login account with administrative access", core.ExitPrecheckFailed)
	}
	data := map[string]interface{}{"verified_admin": admin}
	if alreadyOff {
		return success("SSH password authentication is already disabled", false, data)
	}
	core.ReportProgress(ctx, core.Progress{Stage: "Back up SSH configuration"})
	backupDir := filepath.Join(ctx.Env.DataDir, "backups")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return failed("SSH_CONFIG_BACKUP_FAILED", err.Error(), core.ExitGeneralFailure)
	}
	backup, err := sshConfigTemp(backupDir, original, 0600, 0)
	if err != nil {
		return failed("SSH_CONFIG_BACKUP_FAILED", err.Error(), core.ExitGeneralFailure)
	}
	data["backup"] = backup
	if current, err := os.ReadFile(config); err != nil || !bytes.Equal(current, original) {
		return failed("SSH_CONFIG_CHANGED", "sshd_config changed while access was being verified", core.ExitPrecheckFailed)
	}
	if err := os.Rename(stage, config); err != nil {
		return failed("SSH_CONFIG_WRITE_FAILED", err.Error(), core.ExitGeneralFailure)
	}
	core.ReportProgress(ctx, core.Progress{Stage: "Reload OpenSSH"})
	if err := reloadSSH(ctx, config); err != nil {
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx.Context), 30*time.Second)
		defer cancel()
		restored, restoreErr := sshConfigTemp(filepath.Dir(config), original, info.Mode().Perm(), group)
		if restoreErr == nil {
			defer os.Remove(restored)
			restoreErr = os.Rename(restored, config)
		}
		if restoreErr == nil {
			restoreErr = reloadSSH(recovery, config)
		}
		result := failed("SSH_RELOAD_FAILED", fmt.Sprintf("%v. Previous configuration restored.", err), core.ExitVerificationFailed)
		if restoreErr != nil {
			result = failed("SSH_ROLLBACK_FAILED", fmt.Sprintf("%v. Rollback could not be completed: %v", err, restoreErr), core.ExitVerificationFailed)
		}
		result.Data = data
		return result
	}
	return success("SSH password and keyboard-interactive authentication disabled", true, data)
}

func sshPasswordsOff(settings map[string]string) bool {
	return settings["passwordauthentication"] == "no" && settings["kbdinteractiveauthentication"] == "no"
}

func sshAdminWithKey(ctx core.Context, config string) (string, error) {
	accounts, err := sshAccounts(ctx.Env)
	if err != nil {
		return "", err
	}
	states, err := sshShadow(ctx.Env)
	if err != nil {
		return "", err
	}
	for _, account := range accounts {
		state, ok := states[account.name]
		if !ok || state.expired || !account.loginShell(ctx.Env) {
			continue
		}
		if account.uid != 0 {
			level, passwordless := sshSudoAccess(ctx, account)
			if level != "admin" || (!state.passwordSet && !passwordless) {
				continue
			}
		}
		settings, err := sshdSettings(ctx, config, account.name)
		if err != nil {
			return "", err
		}
		if sshPasswordsOff(settings) && sshAllowsAccount(ctx, ctx.Env, settings, account, state) &&
			sshNoRestriction(settings["forcecommand"]) && sshNoRestriction(settings["chrootdirectory"]) &&
			sshHasAuthorizedKey(ctx, settings, account) {
			return account.name, nil
		}
	}
	return "", nil
}

func sshNoRestriction(value string) bool {
	return value == "" || value == "none"
}

func checkSSHService(ctx context.Context) error {
	unit := adapters.RunWithTimeout(ctx, 10*time.Second, "systemctl", "show", "--property=ExecStart", "--property=MainPID", "ssh.service")
	if unit.ExitCode != 0 {
		return errors.New("Unable to inspect the system OpenSSH service")
	}
	props := map[string]string{}
	for _, line := range strings.Split(unit.Stdout, "\n") {
		name, value, _ := strings.Cut(line, "=")
		props[name] = value
	}
	pid, err := strconv.Atoi(props["MainPID"])
	_, args, ok := strings.Cut(props["ExecStart"], "argv[]=")
	args, _, _ = strings.Cut(args, " ;")
	if err != nil || pid <= 0 || !ok || (args != "/usr/sbin/sshd -D $SSHD_OPTS" && args != "/usr/sbin/sshd -D") {
		return errors.New("An active ssh.service with the standard Ubuntu OpenSSH command is required")
	}
	environ, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return fmt.Errorf("cannot verify ssh.service startup options: %w", err)
	}
	for _, field := range bytes.Split(environ, []byte{0}) {
		if value, found := bytes.CutPrefix(field, []byte("SSHD_OPTS=")); found && len(bytes.TrimSpace(value)) != 0 {
			return errors.New("Review custom SSHD_OPTS before changing SSH authentication")
		}
	}
	commandLine, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil || (!bytes.HasPrefix(commandLine, []byte("sshd: /usr/sbin/sshd -D [listener]")) &&
		!bytes.Equal(commandLine, []byte("/usr/sbin/sshd\x00-D\x00"))) {
		return errors.New("Unable to verify the live OpenSSH command line")
	}
	return nil
}

func reloadSSH(ctx context.Context, config string) error {
	if _, err := sshdOutput(ctx, "-t", "-f", config); err != nil {
		return err
	}
	if run := adapters.RunWithTimeout(ctx, 15*time.Second, "systemctl", "reload", "ssh.service"); run.ExitCode != 0 {
		return fmt.Errorf("ssh.service reload failed: %s", run.Stderr)
	}
	if run := adapters.RunWithTimeout(ctx, 10*time.Second, "systemctl", "is-active", "--quiet", "ssh.service"); run.ExitCode != 0 {
		return errors.New("ssh.service is inactive after reload")
	}
	return nil
}

func sshConfigTemp(dir string, body []byte, mode os.FileMode, group int) (string, error) {
	file, err := os.CreateTemp(dir, ".pizduk-sshd-*")
	if err != nil {
		return "", err
	}
	path := file.Name()
	keep := false
	defer func() {
		if !keep {
			_ = file.Close()
			_ = os.Remove(path)
		}
	}()
	if err := file.Chown(0, group); err != nil {
		return "", err
	}
	if err := file.Chmod(mode); err != nil {
		return "", err
	}
	if _, err := file.Write(body); err != nil {
		return "", err
	}
	if err := file.Sync(); err != nil {
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	keep = true
	return path, nil
}
