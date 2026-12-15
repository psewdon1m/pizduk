package scenarios

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"pizduk/internal/core"
	"pizduk/internal/terminalconfig"
)

func addTerminalWorkspace(r *core.Registry) {
	for _, command := range []struct {
		feature, verb, title string
		enable               bool
	}{
		{"editor", "micro", "Set Micro as the default editor", true},
		{"editor", "reset", "Restore the previous editor configuration", false},
		{"prompt", "kali", "Enable the two-line Kali-style Bash prompt", true},
		{"prompt", "reset", "Restore the previous Bash prompt", false},
	} {
		legacyPath := command.feature + " " + command.verb
		path := []string{"customization", command.feature, command.verb}
		steps := []core.StepSpec{
			{ID: "plan", Name: "Resolve accounts and validate settings"},
			{ID: "apply", Name: "Back up and apply terminal configuration"},
			{ID: "verify", Name: "Verify the resulting configuration"},
		}
		addCLI(r, core.Scenario{
			ID: command.feature + "." + command.verb, APIVersion: 1, CLIPath: path,
			Usage: "pizduk " + strings.Join(path, " ") + " [--user <name> | --root] [--test]",
			Title: command.title, Risk: core.RiskChange, Steps: steps,
			Inputs: []core.InputSpec{{Name: "user", Type: core.InputString}, {Name: "root_only", Type: core.InputBoolean}},
			Handler: func(ctx core.Context, req core.Request, values map[string]interface{}) core.Result {
				name, _ := values["user"].(string)
				rootOnly, _ := values["root_only"].(bool)
				if name != "" && rootOnly {
					return failed("TERMINAL_TARGET_INVALID", "Choose either a user or root", core.ExitInvalidCommand)
				}
				if req.Test {
					return planned(command.title, steps, values)
				}
				return configureTerminalWorkspace(ctx, command.feature, command.enable, name, rootOnly)
			},
		}, legacyPath)
	}
}

type terminalUserPlan struct {
	account *user.User
	options terminalconfig.Options
	changes []terminalconfig.Change
}

func configureTerminalWorkspace(ctx core.Context, feature string, enable bool, name string, rootOnly bool) core.Result {
	if runtime.GOOS != "linux" {
		return failed("TERMINAL_OS_UNSUPPORTED", "Terminal workspace configuration requires Ubuntu Linux", core.ExitUnsupportedOS)
	}
	if osReleaseValue(hostPath(ctx.Env, "/etc/os-release"), "ID") != "ubuntu" {
		return failed("TERMINAL_OS_UNSUPPORTED", "Terminal workspace configuration requires Ubuntu Linux", core.ExitUnsupportedOS)
	}
	if filepath.Clean(ctx.Env.HostRoot) != "/" {
		return failed("TERMINAL_HOST_ROOT_UNSUPPORTED", "Terminal workspace configuration requires the live system account database", core.ExitPrecheckFailed)
	}
	if feature == "editor" && os.Geteuid() != 0 {
		return failed("TERMINAL_ROOT_REQUIRED", "Run this editor command with sudo to configure APT and the system editor", core.ExitInsufficientPrivileges)
	}
	accounts, err := terminalAccounts(feature, name, rootOnly)
	if err != nil {
		return failed("TERMINAL_TARGET_INVALID", err.Error(), core.ExitPrecheckFailed)
	}
	var plans []terminalUserPlan
	var names, clipboardPackages []string
	var clipboard string
	for _, account := range accounts {
		options := terminalconfig.Options{Feature: feature, Enable: enable}
		if terminalSessionBelongsTo(account) {
			options.ConfigHome = os.Getenv("XDG_CONFIG_HOME")
			options.MicroConfig = os.Getenv("MICRO_CONFIG_HOME")
		}
		if feature == "editor" && enable {
			options.Clipboard = "internal"
			if terminalSessionBelongsTo(account) {
				session := graphicalTerminalSession(ctx, account)
				options.Clipboard, clipboardPackages = detectTerminalClipboard(func(key string) string {
					if key == "XDG_SESSION_TYPE" && session != "" {
						return session
					}
					return os.Getenv(key)
				})
			}
			clipboard = options.Clipboard
		}
		changes, err := runTerminalUser(ctx, account, terminalconfig.Work{Operation: "plan", Options: options})
		if err != nil {
			return failed("TERMINAL_CONFIGURATION_INVALID", fmt.Sprintf("%s: %v", account.Username, err), core.ExitPrecheckFailed)
		}
		for _, change := range changes {
			if filepath.Base(change.Path) == "settings.json" {
				// An undo after reset still needs the previously tracked Micro directory.
				options.MicroConfig = filepath.Dir(change.Path)
				break
			}
		}
		plans = append(plans, terminalUserPlan{account, options, changes})
		names = append(names, account.Username)
	}
	var completed []terminalUserPlan
	for _, plan := range plans {
		if len(plan.changes) == 0 {
			continue
		}
		if _, err := runTerminalUser(ctx, plan.account, terminalconfig.Work{Operation: "apply", Options: plan.options, Changes: plan.changes}); err != nil {
			return failed("TERMINAL_CONFIGURATION_FAILED", undoTerminalUsers(ctx, completed, err).Error(), core.ExitGeneralFailure)
		}
		completed = append(completed, plan)
	}

	changed := len(completed) != 0
	data := map[string]interface{}{"users": names}
	if feature == "editor" {
		systemChanged, current, err := configureSystemEditor(ctx, enable, clipboardPackages)
		if err != nil {
			return failed("SYSTEM_EDITOR_CONFIGURATION_FAILED", undoTerminalUsers(ctx, completed, err).Error(), core.ExitGeneralFailure)
		}
		changed = changed || systemChanged
		if current != "" {
			data["editor"] = current
		}
		if clipboard != "" {
			data["clipboard"] = clipboard
		}
	}
	message := "Terminal configuration already matches the requested settings"
	if changed {
		message = "Terminal configuration applied. Open a new Bash session to use the settings."
		if !enable {
			message = "Terminal configuration restored. Open a new Bash session to use the settings."
		}
	}
	return success(message, changed, data)
}

func terminalAccounts(feature, name string, rootOnly bool) ([]*user.User, error) {
	current, err := user.LookupId(strconv.Itoa(os.Geteuid()))
	if err != nil {
		return nil, err
	}
	var accounts []*user.User
	switch {
	case rootOnly || name == "root":
		if current.Uid != "0" {
			return nil, errors.New("Run this command with sudo to configure root")
		}
		accounts = append(accounts, current)
	case name != "":
		selected, err := user.Lookup(name)
		if err != nil {
			return nil, err
		}
		if current.Uid != "0" && current.Uid != selected.Uid {
			return nil, errors.New("Run this command with sudo to configure another user")
		}
		accounts = append(accounts, selected)
	case current.Uid == "0":
		if caller, ok := sudoTerminalCaller(); ok {
			accounts = append(accounts, caller)
		}
		if len(accounts) == 0 || feature == "prompt" {
			accounts = append(accounts, current)
		}
	default:
		// Without sudo the current account is the only available target.
		accounts = append(accounts, current)
	}
	for _, account := range accounts {
		if !filepath.IsAbs(account.HomeDir) || account.HomeDir == "/" {
			return nil, fmt.Errorf("%s has no usable home directory", account.Username)
		}
		if feature == "prompt" {
			entry, err := exec.Command("getent", "passwd", account.Username).Output()
			if err != nil || !strings.HasSuffix(strings.TrimSpace(string(entry)), "/bash") {
				return nil, fmt.Errorf("%s does not have Bash as the login shell", account.Username)
			}
		}
	}
	return accounts, nil
}

func sudoTerminalCaller() (*user.User, bool) {
	if os.Geteuid() != 0 || os.Getenv("SUDO_USER") == "" || os.Getenv("SUDO_UID") == "" {
		return nil, false
	}
	account, err := user.Lookup(os.Getenv("SUDO_USER"))
	return account, err == nil && account.Uid != "0" && account.Uid == os.Getenv("SUDO_UID")
}

func terminalSessionBelongsTo(account *user.User) bool {
	if caller, ok := sudoTerminalCaller(); ok {
		return caller.Uid == account.Uid
	}
	return account.Uid == strconv.Itoa(os.Geteuid())
}

func graphicalTerminalSession(ctx core.Context, account *user.User) string {
	if kind := os.Getenv("XDG_SESSION_TYPE"); kind != "" {
		return kind
	}
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return ""
	}
	// sudo can drop Wayland variables. Query this logind session rather than
	// adopting an unrelated desktop belonging to the same account.
	command := exec.CommandContext(ctx, "/usr/bin/loginctl", "show-session", "self", "-p", "User", "-p", "Type", "-p", "Remote")
	output, err := command.Output()
	if err != nil {
		return ""
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(output), "\n") {
		key, value, _ := strings.Cut(line, "=")
		fields[key] = value
	}
	if fields["User"] == account.Uid && fields["Remote"] == "no" {
		return fields["Type"]
	}
	return ""
}

func detectTerminalClipboard(getenv func(string) string) (string, []string) {
	if getenv("WAYLAND_DISPLAY") != "" || getenv("XDG_SESSION_TYPE") == "wayland" {
		return "external", []string{"wl-clipboard"}
	}
	if getenv("DISPLAY") != "" || getenv("XDG_SESSION_TYPE") == "x11" {
		return "external", []string{"xclip"}
	}
	switch getenv("TERM") {
	case "xterm-kitty", "alacritty", "alacritty-direct", "foot", "foot-extra", "foot-direct", "wezterm", "st", "st-256color":
		return "terminal", nil
	default:
		return "internal", nil
	}
}

func runTerminalUser(ctx core.Context, account *user.User, request terminalconfig.Work) ([]terminalconfig.Change, error) {
	if account.Uid == strconv.Itoa(os.Geteuid()) {
		return terminalconfig.Run(ctx, request)
	}
	program, err := os.Executable()
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, "/usr/bin/setpriv", "--reuid", account.Uid, "--regid", account.Gid, "--init-groups", "--", program, "__terminal-config")
	command.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + account.HomeDir, "USER=" + account.Username, "LOGNAME=" + account.Username, "LC_ALL=C.UTF-8"}
	command.Stdin = bytes.NewReader(payload)
	var diagnostics bytes.Buffer
	command.Stderr = &diagnostics
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("configuration for %s: %w: %s", account.Username, err, strings.TrimSpace(diagnostics.String()))
	}
	var changes []terminalconfig.Change
	if err := json.Unmarshal(output, &changes); err != nil {
		return nil, err
	}
	return changes, nil
}

func undoTerminalUsers(ctx core.Context, completed []terminalUserPlan, cause error) error {
	for i := len(completed) - 1; i >= 0; i-- {
		plan := completed[i]
		_, err := runTerminalUser(ctx, plan.account, terminalconfig.Work{Operation: "undo", Options: plan.options, Changes: plan.changes})
		cause = errors.Join(cause, err)
	}
	return cause
}
