package scenarios

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"

	"pizduk/internal/adapters"
	"pizduk/internal/core"
)

const (
	fail2banUnitName = "fail2ban.service"
	fail2banSSHJail  = "sshd"
)

var fail2banJailName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func addFail2ban(r *core.Registry) {
	jail := core.InputSpec{Name: "jail", Position: 1, Type: core.InputString, Default: fail2banSSHJail}
	unbanJail := jail
	unbanJail.Position = 2
	ip := core.InputSpec{Name: "ip", Position: 1, Type: core.InputString, Required: true, Prompt: "Which IP address should be unbanned?"}

	addCLI(r, core.Scenario{
		ID: "firewall.fail2ban.status", APIVersion: 1, CLIPath: []string{"firewall", "fail2ban", "status"},
		Usage: "pizduk firewall fail2ban status", Title: "Show Fail2ban service and jail status",
		Risk: core.RiskRead, ReadOnly: true, Handler: fail2banStatus,
	})
	addCLI(r, hostScenario("firewall.fail2ban.on", []string{"firewall", "fail2ban", "on"}, "pizduk firewall fail2ban on", "Enable Fail2ban with the Pizduk SSH profile", core.RiskChange, []core.StepSpec{
		{ID: "install", Name: "Install Fail2ban if needed"},
		{ID: "profile", Name: "Write and validate the managed SSH jail"},
		{ID: "service", Name: "Start or reload Fail2ban and enable autostart"},
		{ID: "verify", Name: "Verify that the SSH jail is running"},
	}, fail2banOn))
	addCLI(r, hostScenario("firewall.fail2ban.off", []string{"firewall", "fail2ban", "off"}, "pizduk firewall fail2ban off", "Stop Fail2ban and disable autostart", core.RiskDangerous, []core.StepSpec{
		{ID: "service", Name: "Stop Fail2ban and all its jails, and disable autostart"},
		{ID: "verify", Name: "Verify that Fail2ban is stopped and disabled"},
	}, fail2banOff))
	addCLI(r, core.Scenario{
		ID: "firewall.fail2ban.banlist", APIVersion: 1, CLIPath: []string{"firewall", "fail2ban", "banlist"},
		Usage: "pizduk firewall fail2ban banlist [jail]", Title: "List IPs banned by a Fail2ban jail",
		Risk: core.RiskRead, ReadOnly: true, Inputs: []core.InputSpec{jail}, Handler: fail2banBanlist,
	}, "firewall fail2ban bans", "fw fail2ban bans")
	addCLI(r, hostScenario("firewall.fail2ban.reload", []string{"firewall", "fail2ban", "reload"}, "pizduk firewall fail2ban reload", "Validate and reload Fail2ban configuration", core.RiskChange, []core.StepSpec{
		{ID: "validate", Name: "Validate the Fail2ban configuration"},
		{ID: "reload", Name: "Reload the active Fail2ban configuration"},
		{ID: "verify", Name: "Verify that the Fail2ban client can reach the daemon"},
	}, fail2banReload))
	addCLI(r, core.Scenario{
		ID: "firewall.fail2ban.unban", APIVersion: 1, CLIPath: []string{"firewall", "fail2ban", "unban"},
		Usage: "pizduk firewall fail2ban unban <ip> [jail]", Title: "Unban one IP in a Fail2ban jail",
		Risk: core.RiskChange, Inputs: []core.InputSpec{ip, unbanJail},
		Steps: fail2banUnbanSteps, Handler: fail2banUnban,
	})
}

var fail2banUnbanSteps = []core.StepSpec{
	{ID: "validate", Name: "Validate the IP address and jail"},
	{ID: "unban", Name: "Remove the IP ban from the selected jail"},
}

type fail2banServiceState struct {
	load, active, autostart string
}

func readFail2banService(ctx core.Context) (fail2banServiceState, *core.Result) {
	run := runSystemctl(ctx, "show", "--property=LoadState,ActiveState,UnitFileState", fail2banUnitName)
	var state fail2banServiceState
	if run.ExitCode != 0 {
		result := commandFailed("FAIL2BAN_SERVICE_FAILED", "inspect_service", run)
		return state, &result
	}
	for _, line := range strings.Split(run.Stdout, "\n") {
		name, value, _ := strings.Cut(line, "=")
		switch name {
		case "LoadState":
			state.load = strings.TrimSpace(value)
		case "ActiveState":
			state.active = strings.TrimSpace(value)
		case "UnitFileState":
			state.autostart = strings.TrimSpace(value)
		}
	}
	if state.load == "" || state.active == "" {
		result := failed("FAIL2BAN_SERVICE_UNVERIFIED", "systemd did not report the Fail2ban unit state", core.ExitVerificationFailed)
		return state, &result
	}
	return state, nil
}

func (s fail2banServiceState) stoppedAndDisabled() bool {
	return (s.active == "inactive" || s.active == "failed") &&
		(s.autostart == "disabled" || s.autostart == "masked" || s.load == "not-found")
}

func fail2banStatus(ctx core.Context, _ core.Request, _ map[string]interface{}) core.Result {
	if !adapters.CommandExists("fail2ban-client") {
		return success("Fail2ban is not installed", false, map[string]interface{}{"installed": false})
	}
	state, failure := readFail2banService(ctx)
	if failure != nil {
		return *failure
	}
	data := map[string]interface{}{
		"installed": true, "service_state": state.active, "unit_load_state": state.load,
		"unit_file_state": state.autostart, "jails": []string{}, "sshd_active": false,
	}
	if state.active != "active" {
		return success("Fail2ban service state collected", false, data)
	}
	run := runFail2ban(ctx, "status")
	if run.ExitCode != 0 {
		result := commandFailed("FAIL2BAN_STATUS_FAILED", "status", run)
		result.Data = data
		return result
	}
	var jailListFound bool
	for _, line := range strings.Split(run.Stdout, "\n") {
		_, value, found := strings.Cut(line, "Jail list:")
		if found {
			jails := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\r' })
			data["jails"] = jails
			data["sshd_active"] = containsString(jails, fail2banSSHJail)
			jailListFound = true
			break
		}
	}
	if !jailListFound {
		result := failed("FAIL2BAN_STATUS_UNVERIFIED", "Fail2ban did not report its active jail list", core.ExitVerificationFailed)
		result.Data = data
		return result
	}
	if data["sshd_active"] == true {
		jail := runFail2ban(ctx, "status", fail2banSSHJail)
		if jail.ExitCode != 0 {
			result := commandFailed("FAIL2BAN_STATUS_FAILED", "status_sshd", jail)
			result.Data = data
			return result
		}
		data["sshd_status"] = strings.TrimSpace(jail.Stdout)
	}
	return success("Fail2ban status collected", false, data)
}

func fail2banOn(ctx core.Context, _ core.Request, _ map[string]interface{}) core.Result {
	if failure := requireUbuntuRoot(ctx, "FAIL2BAN_PRECHECK_FAILED"); failure != nil {
		return *failure
	}
	installed := adapters.CommandExists("fail2ban-client")
	if !installed {
		if run := runApt(ctx, "update"); run.ExitCode != 0 {
			return commandFailed("FAIL2BAN_INSTALL_FAILED", "apt_update", run)
		}
		if run := runApt(ctx, "install", "-y", "fail2ban"); run.ExitCode != 0 {
			return commandFailed("FAIL2BAN_INSTALL_FAILED", "install", run)
		}
	}
	result := enableFail2banSSH(ctx, false)
	if !installed {
		result.Changed = true
		if result.Status == core.StatusFailed {
			result.Status = core.StatusPartial
			result.ExitCode = core.ExitPartialSuccess
			result.Message = "Fail2ban was installed, but its SSH protection could not be enabled"
		}
	}
	if result.Status != core.StatusSuccess {
		return result
	}
	resources := loadManaged(ctx.Env)
	trackFail2ban(ctx.Env, &resources)
	if err := saveManaged(ctx.Env, resources); err != nil {
		return managedStateFailure(err)
	}
	return result
}

func trackFail2ban(env core.Environment, resources *managedResources) {
	resources.Packages = mergeUnique(resources.Packages, "fail2ban")
	resources.Services = mergeUnique(resources.Services, fail2banUnitName)
	resources.Files = mergeUnique(resources.Files, hostPath(env, fail2banJailPath))
}

func enableFail2banSSH(ctx core.Context, reloadActive bool) (result core.Result) {
	state, failure := readFail2banService(ctx)
	if failure != nil {
		return *failure
	}
	if state.load != "loaded" {
		return failed("FAIL2BAN_SERVICE_UNAVAILABLE", "The Fail2ban unit is "+state.load, core.ExitPrecheckFailed)
	}
	ports := sshPorts(ctx.Env)
	undoProfile, err := stageFail2banProfile(hostPath(ctx.Env, fail2banJailPath), fail2banSSHDJail(ports))
	if err != nil {
		return failed("FAIL2BAN_CONFIGURATION_FAILED", err.Error(), core.ExitGeneralFailure)
	}
	var action string
	defer func() {
		if result.Status != core.StatusFailed {
			return
		}
		if err := restoreFail2banProfile(ctx, undoProfile, action); err != nil {
			result.Status = core.StatusPartial
			result.ExitCode = core.ExitPartialSuccess
			result.Changed = true
			result.Error.Message += "\nFail2ban rollback failed. " + err.Error()
		}
	}()
	if run := runFail2ban(ctx, "-t"); run.ExitCode != 0 {
		return commandFailed("FAIL2BAN_CONFIGURATION_INVALID", "validate_configuration", run)
	}
	if state.active != "active" {
		action = "start"
		if run := runSystemctl(ctx, "start", fail2banUnitName); run.ExitCode != 0 {
			return commandFailed("FAIL2BAN_SERVICE_FAILED", action, run)
		}
	} else if reloadActive || undoProfile != nil || runFail2ban(ctx, "status", fail2banSSHJail).ExitCode != 0 {
		action = "reload"
		if run := runFail2ban(ctx, "reload"); run.ExitCode != 0 {
			return commandFailed("FAIL2BAN_RELOAD_FAILED", action, run)
		}
	}
	service, jail, ready := waitForFail2banSSHDJail(ctx, fail2banReadyAttempts, fail2banReadyInterval)
	if !ready {
		if service.ExitCode != 0 {
			return commandFailed("FAIL2BAN_VERIFICATION_FAILED", "verify_service", service)
		}
		return commandFailed("FAIL2BAN_VERIFICATION_FAILED", "verify_sshd", jail)
	}

	changed := action != "" || undoProfile != nil
	data := map[string]interface{}{"jail": fail2banSSHJail, "ports": ports, "status": firstLine(jail.Stdout)}
	if state.autostart != "enabled" {
		if run := runSystemctl(ctx, "enable", fail2banUnitName); run.ExitCode != 0 {
			return fail2banAutostartIncomplete(commandFailed("FAIL2BAN_AUTOSTART_FAILED", "enable_service", run), data)
		}
		current, failure := readFail2banService(ctx)
		if failure != nil {
			return fail2banAutostartIncomplete(*failure, data)
		}
		if current.autostart != "enabled" {
			return fail2banAutostartIncomplete(failed("FAIL2BAN_AUTOSTART_FAILED", "systemd did not report persistent autostart", core.ExitVerificationFailed), data)
		}
		changed = true
	}
	return success("Fail2ban SSH protection is enabled", changed, data)
}

func fail2banAutostartIncomplete(result core.Result, data map[string]interface{}) core.Result {
	result.Status = core.StatusPartial
	result.Changed = true
	result.ExitCode = core.ExitPartialSuccess
	result.Message = "The SSH jail is running, but Fail2ban autostart could not be verified"
	result.Data = data
	return result
}

func stageFail2banProfile(path string, want []byte) (func() error, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if err := atomicWrite(path, want, 0644); err != nil {
			return nil, err
		}
		return func() error { return os.Remove(path) }, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", path)
	}
	before, err := os.ReadFile(path)
	if err != nil || bytes.Equal(before, want) {
		return nil, err
	}
	mode := info.Mode().Perm()
	if err := atomicWrite(path, want, mode); err != nil {
		return nil, err
	}
	return func() error { return atomicWrite(path, before, mode) }, nil
}

func restoreFail2banProfile(ctx core.Context, undo func() error, action string) error {
	if undo != nil {
		if err := undo(); err != nil {
			return err
		}
	}
	ctx.Context = context.WithoutCancel(ctx.Context)
	var run adapters.CommandResult
	switch {
	case action == "start":
		run = runSystemctl(ctx, "stop", fail2banUnitName)
	case action == "reload" && undo != nil:
		run = runFail2ban(ctx, "reload")
	default:
		return nil
	}
	if run.ExitCode != 0 {
		failure := commandFailed("FAIL2BAN_ROLLBACK_FAILED", "restore_service", run)
		return errors.New(failure.Error.Message)
	}
	return nil
}

func fail2banOff(ctx core.Context, _ core.Request, _ map[string]interface{}) core.Result {
	if failure := requireLinuxRoot("FAIL2BAN_PRECHECK_FAILED"); failure != nil {
		return *failure
	}
	if !adapters.CommandExists("fail2ban-client") {
		return success("Fail2ban is not installed", false, nil)
	}
	state, failure := readFail2banService(ctx)
	if failure != nil {
		return *failure
	}
	if state.stoppedAndDisabled() {
		return success("Fail2ban is already stopped and disabled", false, nil)
	}
	if run := runSystemctl(ctx, "disable", "--now", fail2banUnitName); run.ExitCode != 0 {
		return commandFailed("FAIL2BAN_SERVICE_FAILED", "disable_service", run)
	}
	state, failure = readFail2banService(ctx)
	if failure != nil {
		return *failure
	}
	if !state.stoppedAndDisabled() {
		return failed("FAIL2BAN_VERIFICATION_FAILED", "Fail2ban did not reach a stopped and disabled state", core.ExitVerificationFailed)
	}
	return success("Fail2ban is stopped and autostart is disabled", true, nil)
}

func fail2banReload(ctx core.Context, _ core.Request, _ map[string]interface{}) core.Result {
	if failure := requireLinuxRoot("FAIL2BAN_PRECHECK_FAILED"); failure != nil {
		return *failure
	}
	if !adapters.CommandExists("fail2ban-client") {
		return failed("FAIL2BAN_NOT_INSTALLED", "Fail2ban is not installed", core.ExitPrecheckFailed)
	}
	state, failure := readFail2banService(ctx)
	if failure != nil {
		return *failure
	}
	if state.active != "active" {
		return failed("FAIL2BAN_INACTIVE", "Fail2ban is stopped. Run pizduk firewall fail2ban on to start it.", core.ExitPrecheckFailed)
	}
	if run := runFail2ban(ctx, "-t"); run.ExitCode != 0 {
		return commandFailed("FAIL2BAN_CONFIGURATION_INVALID", "validate_configuration", run)
	}
	if run := runFail2ban(ctx, "reload"); run.ExitCode != 0 {
		return commandFailed("FAIL2BAN_RELOAD_FAILED", "reload", run)
	}
	if run := runFail2ban(ctx, "ping"); run.ExitCode != 0 {
		return commandFailed("FAIL2BAN_VERIFICATION_FAILED", "ping", run)
	}
	return success("Fail2ban configuration reloaded", true, nil)
}

func fail2banBanlist(ctx core.Context, _ core.Request, inputs map[string]interface{}) core.Result {
	jail := strings.TrimSpace(inputs["jail"].(string))
	if !fail2banJailName.MatchString(jail) {
		return failed("FAIL2BAN_JAIL_INVALID", "Enter a valid Fail2ban jail name", core.ExitInvalidCommand)
	}
	if !adapters.CommandExists("fail2ban-client") {
		return failed("FAIL2BAN_NOT_INSTALLED", "Fail2ban is not installed", core.ExitPrecheckFailed)
	}
	run := runFail2ban(ctx, "get", jail, "banip")
	if run.ExitCode != 0 {
		return commandFailed("FAIL2BAN_BANLIST_FAILED", "banlist", run)
	}
	addresses := strings.Fields(run.Stdout)
	return success("Fail2ban ban list collected", false, map[string]interface{}{
		"jail": jail, "banned_ips": addresses, "count": len(addresses),
	})
}

func fail2banUnban(ctx core.Context, req core.Request, inputs map[string]interface{}) core.Result {
	jail := strings.TrimSpace(inputs["jail"].(string))
	if !fail2banJailName.MatchString(jail) {
		return failed("FAIL2BAN_JAIL_INVALID", "Enter a valid Fail2ban jail name", core.ExitInvalidCommand)
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(inputs["ip"].(string)))
	if err != nil || ip.Zone() != "" {
		return failed("FAIL2BAN_IP_INVALID", "Enter one IPv4 or IPv6 address", core.ExitInvalidCommand)
	}
	data := map[string]interface{}{"jail": jail, "ip": ip.String()}
	if req.Test {
		return planned("IP would be unbanned from the selected jail", fail2banUnbanSteps, data)
	}
	if failure := requireLinuxRoot("FAIL2BAN_PRECHECK_FAILED"); failure != nil {
		return *failure
	}
	if !adapters.CommandExists("fail2ban-client") {
		return failed("FAIL2BAN_NOT_INSTALLED", "Fail2ban is not installed", core.ExitPrecheckFailed)
	}
	run := runFail2ban(ctx, "set", jail, "unbanip", ip.String())
	if run.ExitCode != 0 {
		return commandFailed("FAIL2BAN_UNBAN_FAILED", "unban", run)
	}
	count, err := strconv.Atoi(strings.TrimSpace(run.Stdout))
	if err != nil || count < 0 {
		return failed("FAIL2BAN_UNBAN_UNVERIFIED", "Fail2ban did not return an unban count", core.ExitVerificationFailed)
	}
	if count == 0 {
		return success("IP was not banned in the selected jail", false, data)
	}
	return success("IP unbanned from the selected jail", true, data)
}
