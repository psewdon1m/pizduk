package scenarios

import (
	"bytes"
	"context"
	"crypto/rsa"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"

	"pizduk/internal/adapters"
	"pizduk/internal/core"
)

const sshConfigPath = "/etc/ssh/sshd_config"

var sshConfigDirective = regexp.MustCompile("^[a-z][a-z0-9]*$")

type sshPolicy struct {
	passwordOverride   bool
	connectionSpecific bool
}

func scanSSHPolicy(config, directory string) (sshPolicy, error) {
	var policy sshPolicy
	err := policy.scan(config, directory, false, false, 0)
	return policy, err
}

func (p *sshPolicy) scan(config, directory string, matched, connection bool, depth int) error {
	if depth >= 16 {
		return fmt.Errorf("too many nested SSH Include directives")
	}
	body, err := os.ReadFile(config)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(body), "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		end := strings.IndexAny(line, " \t=")
		if end < 0 {
			continue
		}
		directive := strings.ToLower(line[:end])
		if !sshConfigDirective.MatchString(directive) {
			return fmt.Errorf("cannot verify SSH directive syntax in %s", config)
		}
		value := strings.Trim(strings.TrimSpace(strings.TrimLeft(line[end:], " \t=")), "\r")
		switch directive {
		case "include":
			if strings.ContainsAny(value, "'\"\\{}[]~%") {
				return fmt.Errorf("cannot verify SSH Include syntax in %s", config)
			}
			for _, pattern := range strings.Fields(value) {
				if !filepath.IsAbs(pattern) {
					pattern = filepath.Join(directory, pattern)
				}
				files, err := filepath.Glob(pattern)
				if err != nil {
					return err
				}
				for _, file := range files {
					if err := p.scan(file, directory, matched, connection, depth+1); err != nil {
						return err
					}
				}
			}
		case "match":
			matched, connection = true, false
			words := strings.Fields(value)
			if strings.EqualFold(value, "all") {
				continue
			}
			for i := 0; i < len(words); i += 2 {
				if !strings.EqualFold(words[i], "user") && !strings.EqualFold(words[i], "group") {
					connection = true
				}
			}
		case "passwordauthentication", "kbdinteractiveauthentication", "challengeresponseauthentication":
			if matched && !strings.EqualFold(strings.Trim(value, "\""), "no") {
				p.passwordOverride = true
			}
		case "permitrootlogin", "pubkeyauthentication", "authenticationmethods", "authorizedkeysfile",
			"authorizedkeyscommand", "allowusers", "denyusers", "allowgroups", "denygroups", "forcecommand",
			"pubkeyacceptedalgorithms", "pubkeyacceptedkeytypes", "requiredrsasize", "revokedkeys", "chrootdirectory",
			"refuseconnection":
			p.connectionSpecific = p.connectionSpecific || connection
		}
	}
	return nil
}

func sshdOutput(ctx context.Context, args ...string) ([]byte, error) {
	timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(timeout, "/usr/sbin/sshd", args...).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("sshd: %v: %s", err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

func sshdSettings(ctx context.Context, config, username string) (map[string]string, error) {
	args := []string{"-T", "-f", config}
	if username != "" {
		args = append(args, "-C", "user="+username+",host=localhost,addr=127.0.0.1,laddr=127.0.0.1,lport=22")
	}
	body, err := sshdOutput(ctx, args...)
	if err != nil {
		return nil, err
	}
	values := make(map[string]string)
	for _, line := range strings.Split(string(body), "\n") {
		key, value, _ := strings.Cut(line, " ")
		values[key] = strings.TrimSpace(values[key] + " " + value)
	}
	return values, nil
}

type sshAccountState struct {
	passwordSet, locked, expired bool
}

func sshShadow(env core.Environment) (map[string]sshAccountState, error) {
	body, err := os.ReadFile(hostPath(env, "/etc/shadow"))
	if err != nil {
		return nil, err
	}
	result := map[string]sshAccountState{}
	today := time.Now().Unix() / 86400
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) < 8 {
			continue
		}
		date, err := strconv.ParseInt(fields[7], 10, 64)
		expired := err == nil && date >= 0 && date <= today
		locked := strings.HasPrefix(fields[1], "!") || strings.HasPrefix(fields[1], "*")
		last, lastErr := strconv.ParseInt(fields[2], 10, 64)
		max, maxErr := strconv.ParseInt(fields[4], 10, 64)
		if lastErr == nil && (last == 0 || (maxErr == nil && max >= 0 &&
			last >= 0 && last <= today && max <= today-last)) {
			expired = true
		}
		result[fields[0]] = sshAccountState{fields[1] != "" && !locked, locked, expired}
	}
	return result, nil
}

func opensshPattern(pattern, value string) bool {
	escaped := regexp.QuoteMeta(pattern)
	expression := strings.NewReplacer("\\*", ".*", "\\?", ".").Replace(escaped)
	match, _ := regexp.MatchString("^"+expression+"$", value)
	return match
}

func sshDenied(patterns []string, name string) bool {
	for _, pattern := range patterns {
		for _, positive := range strings.Split(pattern, ",") {
			if !strings.HasPrefix(positive, "!") && opensshPattern(positive, name) {
				return true
			}
		}
	}
	return false
}

func sshUserAllowed(settings map[string]string, name string) bool {
	for _, pattern := range strings.Fields(settings["denyusers"]) {
		user, _, _ := strings.Cut(pattern, "@")
		if sshDenied([]string{user}, name) {
			return false
		}
	}
	allow := strings.Fields(settings["allowusers"])
	if len(allow) == 0 {
		return true
	}
	for _, pattern := range allow {
		if !strings.Contains(pattern, "@") && opensshPattern(pattern, name) {
			return true
		}
	}
	return false
}

func sshGroupAllowed(ctx context.Context, settings map[string]string, name string) bool {
	allow := strings.Fields(settings["allowgroups"])
	deny := strings.Fields(settings["denygroups"])
	if len(allow)+len(deny) == 0 {
		return true
	}
	timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body, err := exec.CommandContext(timeout, "id", "-Gn", "--", name).Output()
	if err != nil {
		return false
	}
	groups := strings.Fields(string(body))
	for _, group := range groups {
		if sshDenied(deny, group) {
			return false
		}
	}
	for _, group := range groups {
		for _, pattern := range allow {
			if opensshPattern(pattern, group) {
				return true
			}
		}
	}
	return len(allow) == 0
}

func sshAllowsMethod(settings map[string]string, name string) bool {
	for _, method := range strings.Fields(settings["authenticationmethods"]) {
		if method == "any" || method == name {
			return true
		}
	}
	return false
}

func sshAllowsAccount(ctx context.Context, env core.Environment, settings map[string]string, account sshAccount, state sshAccountState) bool {
	_, noLoginErr := os.Lstat(hostPath(env, "/etc/nologin"))
	if !account.loginShell(env) || state.expired || settings["refuseconnection"] == "yes" ||
		(state.locked && settings["usepam"] != "yes") ||
		(account.uid != 0 && !os.IsNotExist(noLoginErr)) {
		return false
	}
	if account.uid == 0 && settings["permitrootlogin"] != "yes" && settings["permitrootlogin"] != "without-password" &&
		settings["permitrootlogin"] != "prohibit-password" {
		return false
	}
	return sshUserAllowed(settings, account.name) && sshGroupAllowed(ctx, settings, account.name)
}

func sshKeyPermitted(settings map[string]string, key ssh.PublicKey) bool {
	algorithms := "," + settings["pubkeyacceptedalgorithms"] + ","
	if key.Type() != ssh.KeyAlgoRSA {
		return strings.Contains(algorithms, ","+key.Type()+",")
	}
	if !strings.Contains(algorithms, ",rsa-sha2-256,") && !strings.Contains(algorithms, ",rsa-sha2-512,") &&
		!strings.Contains(algorithms, ",ssh-rsa,") {
		return false
	}
	size, _ := strconv.Atoi(settings["requiredrsasize"])
	public, ok := key.(ssh.CryptoPublicKey)
	if !ok {
		return false
	}
	rsaKey, ok := public.CryptoPublicKey().(*rsa.PublicKey)
	return ok && rsaKey.N.BitLen() >= max(1024, size)
}

func sshUnrestrictedKey(options []string) bool {
	for _, option := range options {
		switch option {
		case "restrict", "no-agent-forwarding", "no-port-forwarding", "no-X11-forwarding", "no-user-rc":
		default:
			return false
		}
	}
	return true
}

func sshHasAuthorizedKey(ctx core.Context, settings map[string]string, account sshAccount) bool {
	if settings["pubkeyauthentication"] != "yes" || !sshAllowsMethod(settings, "publickey") ||
		(settings["revokedkeys"] != "" && settings["revokedkeys"] != "none") {
		return false
	}
	home := hostPath(ctx.Env, account.home)
	for _, path := range strings.Fields(settings["authorizedkeysfile"]) {
		if path == "none" {
			continue
		}
		path = strings.NewReplacer("%%", "%", "%h", account.home, "%u", account.name, "%U", strconv.Itoa(account.uid)).Replace(path)
		if !filepath.IsAbs(path) {
			path = filepath.Join(account.home, path)
		}
		path = hostPath(ctx.Env, path)
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			info, err := os.Lstat(dir)
			if err != nil || !info.IsDir() || !ownedSSHPath(info, account.uid) {
				path = ""
				break
			}
			if dir == home || filepath.Dir(dir) == dir {
				break
			}
		}
		if path == "" {
			continue
		}
		body, _, err := readAuthorizedKeys(unix.AT_FDCWD, path, account.uid, true)
		if err != nil {
			continue
		}
		for _, line := range bytes.Split(body, []byte{'\n'}) {
			key, _, options, _, err := ssh.ParseAuthorizedKey(line)
			if err == nil && sshUnrestrictedKey(options) && sshKeyPermitted(settings, key) {
				if account.uid == 0 || sshKeyReadable(ctx, account.name, path) {
					return true
				}
				break
			}
		}
	}
	return false
}

func sshKeyReadable(ctx context.Context, name, path string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "runuser", "-u", name, "--", "/usr/bin/test", "-r", path).Run() == nil
}

func sshSudoAccess(ctx context.Context, account sshAccount) (level string, passwordless bool) {
	if os.Geteuid() != 0 {
		return "unknown", false
	}
	if _, err := exec.LookPath("sudo"); err != nil {
		return "none", false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, shell := range []string{"/bin/sh", "/bin/bash"} {
		command := exec.CommandContext(ctx, "sudo", "-n", "-ll", "-U", account.name, "-u", "root", shell)
		command.Env = append(os.Environ(), "LC_ALL=C")
		body, err := command.Output()
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(body), "\n") {
			if options, found := strings.CutPrefix(strings.TrimSpace(line), "Options:"); found {
				for _, option := range strings.Split(options, ",") {
					passwordless = passwordless || strings.TrimSpace(option) == "!authenticate"
				}
			}
		}
		return "admin", passwordless
	}
	command := exec.CommandContext(ctx, "sudo", "-n", "-ll", "-U", account.name)
	command.Env = append(os.Environ(), "LC_ALL=C")
	body, err := command.Output()
	if err != nil {
		return "unknown", false
	}
	commands := false
	for _, line := range strings.Split(string(body), "\n") {
		if strings.TrimSpace(line) == "Commands:" {
			commands = true
		} else if !strings.HasPrefix(line, "\t") {
			commands = false
		} else if commands && !strings.HasPrefix(strings.TrimSpace(line), "!") {
			return "limited", false
		}
	}
	return "none", false
}

type UserAccessStatus struct {
	Username string `json:"username"`
	UID      int    `json:"uid"`
	Root     bool   `json:"root"`
	Sudo     string `json:"sudo"`
	SSH      string `json:"ssh"`
}

func userStatus(ctx core.Context, _ core.Request, _ map[string]interface{}) core.Result {
	accounts, err := sshAccounts(ctx.Env)
	if err != nil {
		return failed("USER_STATUS_FAILED", err.Error(), core.ExitPrecheckFailed)
	}
	config := hostPath(ctx.Env, sshConfigPath)
	states, shadowErr := sshShadow(ctx.Env)
	policy, policyErr := scanSSHPolicy(config, filepath.Dir(config))
	_, installed := os.Stat("/usr/sbin/sshd")
	service := "unknown"
	if installed != nil {
		service = "unavailable"
	} else if run := adapters.RunWithTimeout(ctx, 5*time.Second, "systemctl", "is-active", "--quiet", "ssh.service", "ssh.socket"); run.ExitCode == 0 {
		service = "active"
	} else if run.ExitCode == 3 {
		service = "inactive"
	}
	users := make([]UserAccessStatus, 0, len(accounts))
	for _, account := range accounts {
		sudo, _ := sshSudoAccess(ctx, account)
		row := UserAccessStatus{
			Username: account.name, UID: account.uid, Root: account.uid == 0,
			Sudo: sudo, SSH: "unknown",
		}
		state, ok := states[account.name]
		switch {
		case !account.loginShell(ctx.Env) || (ok && state.expired):
			row.SSH = "blocked"
		case installed != nil:
			row.SSH = "unavailable"
		case shadowErr == nil && policyErr == nil && !policy.connectionSpecific && ok:
			if settings, err := sshdSettings(ctx, config, account.name); err == nil {
				row.SSH = sshAccountMethods(ctx, settings, account, state)
			}
		}
		users = append(users, row)
	}
	return success("Local user access", false, map[string]interface{}{"users": users, "ssh_service": service})
}

func sshAccountMethods(ctx core.Context, settings map[string]string, account sshAccount, state sshAccountState) string {
	if !sshAllowsAccount(ctx, ctx.Env, settings, account, state) {
		for _, pattern := range strings.Fields(settings["allowusers"] + " " + settings["denyusers"]) {
			user, _, scoped := strings.Cut(pattern, "@")
			if scoped && opensshPattern(user, account.name) {
				return "conditional"
			}
		}
		return "blocked"
	}
	var methods []string
	if sshHasAuthorizedKey(ctx, settings, account) {
		methods = append(methods, "key")
	}
	if account.uid != 0 || settings["permitrootlogin"] == "yes" {
		if settings["passwordauthentication"] == "yes" && sshAllowsMethod(settings, "password") &&
			(state.passwordSet || (settings["permitemptypasswords"] == "yes" && !state.locked)) {
			methods = append(methods, "password")
		}
		if settings["kbdinteractiveauthentication"] == "yes" && sshAllowsMethod(settings, "keyboard-interactive") {
			methods = append(methods, "keyboard-interactive")
		}
	}
	if len(methods) > 0 {
		if !sshNoRestriction(settings["forcecommand"]) || !sshNoRestriction(settings["chrootdirectory"]) {
			return strings.Join(methods, ", ") + " (restricted)"
		}
		return strings.Join(methods, ", ")
	}
	if settings["pubkeyauthentication"] == "yes" || settings["hostbasedauthentication"] == "yes" ||
		settings["gssapiauthentication"] == "yes" || settings["authenticationmethods"] != "any" {
		return "unverified"
	}
	return "none"
}
