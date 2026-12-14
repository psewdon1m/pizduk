package scenarios

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pizduk/internal/adapters"
	"pizduk/internal/core"
)

const (
	oldXrayUser           = "sindri-xray"
	oldXrayTable          = "sindri_xray"
	xrayTable             = "pizduk_xray"
	oldRoutingServicePath = "/etc/systemd/system/" + oldRoutingUnit
	oldRoutingScriptPath  = "/usr/local/lib/sindri/xray-routing"
	oldXrayMarkerPath     = "/etc/sindri/xray/managed.json"
)

type xrayNameMigration struct {
	Proxy, Route, Script          nameEdit
	NewRoute, NewScript           string
	RouteActive, ProxyActive      bool
	RouteEnabled, UID, GID, Rules string
}

func planXrayNameMigration(ctx core.Context) (*xrayNameMigration, error) {
	legacyMarker := hostPath(ctx.Env, oldXrayMarkerPath)
	if !namePathExists(legacyMarker) {
		if namePathExists(hostPath(ctx.Env, oldRoutingServicePath)) || namePathExists(hostPath(ctx.Env, oldRoutingScriptPath)) {
			return nil, errors.New("legacy Xray routing files exist without a managed installation marker")
		}
		return nil, nil
	}
	marker, err := readNameFile(legacyMarker)
	if err != nil {
		return nil, err
	}
	var ownership struct {
		Schema int
		Owner  string
	}
	if json.Unmarshal(marker, &ownership) != nil || ownership.Schema != 1 || ownership.Owner != "sindri" {
		return nil, errors.New("the legacy Xray ownership marker is invalid")
	}
	plan := xrayNameMigration{
		NewRoute:  hostPath(ctx.Env, xrayRoutingServicePath),
		NewScript: hostPath(ctx.Env, xrayRoutingScriptPath),
	}
	if namePathExists(plan.NewRoute) || namePathExists(plan.NewScript) ||
		adapters.Run(ctx, "getent", "passwd", xrayServiceUser).ExitCode == 0 || adapters.Run(ctx, "getent", "group", xrayServiceUser).ExitCode == 0 {
		return nil, errors.New("the Pizduk Xray unit, script or account already exists")
	}
	for _, unit := range []string{xrayServiceName, oldRoutingUnit, xrayRoutingServiceName} {
		for _, base := range []string{"/etc/systemd/system", "/run/systemd/system"} {
			path := hostPath(ctx.Env, filepath.Join(base, unit+".d"))
			entries, err := os.ReadDir(path)
			if err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			if len(entries) != 0 {
				return nil, fmt.Errorf("review Xray systemd overrides before migrating: %s", path)
			}
		}
	}
	for path, edit := range map[string]*nameEdit{
		xraySystemdServicePath: &plan.Proxy, oldRoutingServicePath: &plan.Route, oldRoutingScriptPath: &plan.Script,
	} {
		edit.Path = hostPath(ctx.Env, path)
		edit.Before, err = readNameFile(edit.Path)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(edit.Path)
		if err != nil {
			return nil, err
		}
		edit.Mode = info.Mode().Perm()
	}
	if !strings.Contains(string(plan.Proxy.Before), "Requires="+oldRoutingUnit) ||
		!strings.Contains(string(plan.Proxy.Before), "User="+oldXrayUser) ||
		!strings.Contains(string(plan.Proxy.Before), "Group="+oldXrayUser) ||
		!strings.Contains(string(plan.Route.Before), "ExecStop="+oldRoutingScriptPath+" off") ||
		!strings.Contains(string(plan.Script.Before), oldXrayTable) {
		return nil, errors.New("the existing Xray unit or routing script does not match the managed legacy layout")
	}
	replace := strings.NewReplacer(oldRoutingUnit, xrayRoutingServiceName, oldXrayUser, xrayServiceUser,
		oldRoutingScriptPath, xrayRoutingScriptPath, oldXrayTable, xrayTable, "Sindri", "Pizduk")
	for _, edit := range []*nameEdit{&plan.Proxy, &plan.Route, &plan.Script} {
		edit.After = []byte(replace.Replace(string(edit.Before)))
	}
	plan.UID, err = accountID(ctx, "-u", oldXrayUser)
	if err != nil {
		return nil, err
	}
	plan.GID, err = accountID(ctx, "-g", oldXrayUser)
	if err != nil {
		return nil, err
	}
	plan.Rules, err = xrayTableRules(ctx, oldXrayTable)
	if err != nil {
		return nil, err
	}
	if current, err := xrayTableRules(ctx, xrayTable); err != nil || current != "" {
		return nil, errors.Join(errors.New("could not verify that the Pizduk nftables table is absent"), err)
	}
	plan.RouteActive = runSystemctl(ctx, "is-active", "--quiet", oldRoutingUnit).ExitCode == 0
	plan.ProxyActive = runSystemctl(ctx, "is-active", "--quiet", xrayServiceName).ExitCode == 0
	plan.RouteEnabled = strings.TrimSpace(runSystemctl(ctx, "is-enabled", oldRoutingUnit).Stdout)
	if plan.RouteEnabled != "enabled" && plan.RouteEnabled != "enabled-runtime" && plan.RouteEnabled != "disabled" {
		return nil, fmt.Errorf("unexpected Xray routing unit enablement: %q", plan.RouteEnabled)
	}
	if plan.RouteActive != (plan.Rules != "") || (plan.ProxyActive && !plan.RouteActive) {
		return nil, errors.New("legacy Xray routing is inconsistent; repair it before migrating")
	}
	return &plan, nil
}

func (plan xrayNameMigration) apply(ctx core.Context) error {
	if plan.ProxyActive {
		if err := migrationCommand(ctx, "systemctl", "stop", xrayServiceName); err != nil {
			return err
		}
	}
	if err := migrationCommand(ctx, "groupmod", "-n", xrayServiceUser, oldXrayUser); err != nil {
		return err
	}
	if err := migrationCommand(ctx, "usermod", "-l", xrayServiceUser, oldXrayUser); err != nil {
		return err
	}
	uid, uidErr := accountID(ctx, "-u", xrayServiceUser)
	gid, gidErr := accountID(ctx, "-g", xrayServiceUser)
	if uidErr != nil || gidErr != nil || uid != plan.UID || gid != plan.GID {
		return errors.New("Xray's numeric account identity did not survive the rename")
	}
	// The running rules keep traffic fail-closed while the proxy is stopped.
	// Runtime drop-ins suppress ExecStop only for the live handoff. A reboot
	// always uses the real units, which reestablish the rules from scratch.
	for _, file := range []struct {
		path string
		body []byte
		mode os.FileMode
	}{
		{plan.NewScript, plan.Script.After, plan.Script.Mode},
		{plan.NewRoute, plan.Route.After, plan.Route.Mode},
		{plan.Proxy.Path, plan.Proxy.After, plan.Proxy.Mode},
	} {
		if err := atomicWrite(file.path, file.body, file.mode); err != nil {
			return err
		}
	}
	if err := freezeRoutingUnits(ctx, true); err != nil {
		return err
	}
	if err := migrationCommand(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if plan.RouteActive {
		if err := swapXrayTable(ctx, oldXrayTable, xrayTable, plan.Rules); err != nil {
			return err
		}
		if err := migrationCommand(ctx, "systemctl", "start", xrayRoutingServiceName); err != nil {
			return err
		}
		if err := migrationCommand(ctx, "systemctl", "stop", oldRoutingUnit); err != nil {
			return err
		}
	}
	if plan.RouteEnabled != "disabled" {
		if err := setRoutingEnablement(ctx, xrayRoutingServiceName, plan.RouteEnabled, true); err != nil {
			return err
		}
		if err := setRoutingEnablement(ctx, oldRoutingUnit, plan.RouteEnabled, false); err != nil {
			return err
		}
	}
	if err := os.Remove(plan.Route.Path); err != nil {
		return err
	}
	if err := os.Remove(plan.Script.Path); err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(plan.Script.Path)) // remove the empty product directory, if it is empty
	if err := freezeRoutingUnits(ctx, false); err != nil {
		return err
	}
	if err := migrationCommand(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if plan.ProxyActive {
		if err := migrationCommand(ctx, "systemctl", "start", xrayServiceName); err != nil {
			return err
		}
		if err := migrationCommand(ctx, "systemctl", "is-active", "--quiet", xrayServiceName); err != nil {
			return err
		}
	}
	if plan.RouteActive {
		if err := migrationCommand(ctx, "systemctl", "is-active", "--quiet", xrayRoutingServiceName); err != nil {
			return err
		}
		if err := migrationCommand(ctx, "nft", "list", "table", "inet", xrayTable); err != nil {
			return err
		}
	}
	return nil
}

func (plan xrayNameMigration) rollback(ctx core.Context) error {
	newRouteExists := namePathExists(plan.NewRoute)
	newUserExists := adapters.Run(ctx, "getent", "passwd", xrayServiceUser).ExitCode == 0
	newGroupExists := adapters.Run(ctx, "getent", "group", xrayServiceUser).ExitCode == 0
	if newUserExists && runSystemctl(ctx, "is-active", "--quiet", xrayServiceName).ExitCode == 0 {
		if err := migrationCommand(ctx, "systemctl", "stop", xrayServiceName); err != nil {
			return err
		}
	}
	if err := atomicWrite(plan.Route.Path, plan.Route.Before, plan.Route.Mode); err != nil {
		return err
	}
	if err := freezeRoutingUnits(ctx, true); err != nil {
		return err
	}
	if err := migrationCommand(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if plan.RouteActive {
		oldRules, err := xrayTableRules(ctx, oldXrayTable)
		if err != nil {
			return err
		}
		if oldRules == "" {
			newRules, err := xrayTableRules(ctx, xrayTable)
			if err != nil {
				return err
			}
			if newRules != "" {
				if err := swapXrayTable(ctx, xrayTable, oldXrayTable, newRules); err != nil {
					return err
				}
			} else if err := loadXrayRules(ctx, plan.Rules); err != nil {
				return err
			}
		}
		if err := migrationCommand(ctx, "systemctl", "start", oldRoutingUnit); err != nil {
			return err
		}
	}
	if newRouteExists && runSystemctl(ctx, "is-active", "--quiet", xrayRoutingServiceName).ExitCode == 0 {
		if err := migrationCommand(ctx, "systemctl", "stop", xrayRoutingServiceName); err != nil {
			return err
		}
	}
	if plan.RouteEnabled != "disabled" {
		if newRouteExists {
			if err := setRoutingEnablement(ctx, xrayRoutingServiceName, plan.RouteEnabled, false); err != nil {
				return err
			}
		}
		if err := setRoutingEnablement(ctx, oldRoutingUnit, plan.RouteEnabled, true); err != nil {
			return err
		}
	}
	if newUserExists {
		if err := migrationCommand(ctx, "usermod", "-l", oldXrayUser, xrayServiceUser); err != nil {
			return err
		}
	}
	if newGroupExists {
		if err := migrationCommand(ctx, "groupmod", "-n", oldXrayUser, xrayServiceUser); err != nil {
			return err
		}
	}
	for _, file := range []nameEdit{plan.Proxy, plan.Route, plan.Script} {
		if err := atomicWrite(file.Path, file.Before, file.Mode); err != nil {
			return err
		}
	}
	for _, path := range []string{plan.NewRoute, plan.NewScript} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := freezeRoutingUnits(ctx, false); err != nil {
		return err
	}
	if err := migrationCommand(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if plan.ProxyActive {
		return migrationCommand(ctx, "systemctl", "start", xrayServiceName)
	}
	return nil
}

func freezeRoutingUnits(ctx core.Context, frozen bool) error {
	for _, unit := range []string{oldRoutingUnit, xrayRoutingServiceName} {
		file := hostPath(ctx.Env, "/run/systemd/system/"+unit+".d/90-pizduk-name-migration.conf")
		if frozen {
			const contents = "[Service]\nExecStart=\nExecStart=/bin/true\nExecStop=\nExecStop=/bin/true\n"
			if err := atomicWrite(file, []byte(contents), 0644); err != nil {
				return err
			}
		} else {
			if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
				return err
			}
			_ = os.Remove(filepath.Dir(file))
		}
	}
	return nil
}

func setRoutingEnablement(ctx core.Context, unit, previous string, enable bool) error {
	verb := "disable"
	if enable {
		verb = "enable"
	}
	args := []string{verb, unit}
	if previous == "enabled-runtime" {
		args = append(args, "--runtime")
	}
	return migrationCommand(ctx, "systemctl", args...)
}

func accountID(ctx core.Context, flag, account string) (string, error) {
	result := adapters.Run(ctx, "id", flag, account)
	if result.ExitCode != 0 {
		return "", fmt.Errorf("cannot resolve %s for Xray account %s", flag, account)
	}
	return strings.TrimSpace(result.Stdout), nil
}

func migrationCommand(ctx core.Context, executable string, arguments ...string) error {
	result := adapters.Run(ctx, executable, arguments...)
	if result.ExitCode != 0 {
		return fmt.Errorf("%s %s: %s", executable, strings.Join(arguments, " "), commandResultMessage(result))
	}
	return nil
}

func xrayTableRules(ctx core.Context, table string) (string, error) {
	result := adapters.RunWithEnvTimeout(ctx, map[string]string{"LC_ALL": "C"}, 10*time.Second, "nft", "-n", "list", "table", "inet", table)
	if result.ExitCode != 0 {
		if strings.Contains(result.Stderr, "No such file or directory") {
			return "", nil
		}
		return "", fmt.Errorf("inspect Xray nftables table %s: %s", table, commandResultMessage(result))
	}
	body := strings.TrimSpace(result.Stdout)
	if !strings.HasPrefix(body, "table inet "+table+" {") {
		return "", fmt.Errorf("unexpected nftables output for %s", table)
	}
	return body, nil
}

func swapXrayTable(ctx core.Context, previous, next, previousRules string) error {
	rules := strings.Replace(previousRules, "table inet "+previous+" {", "table inet "+next+" {", 1)
	return loadXrayRules(ctx, "delete table inet "+previous+"\n"+rules)
}

func loadXrayRules(ctx core.Context, rules string) error {
	for _, args := range [][]string{{"-c", "-f", "-"}, {"-f", "-"}} {
		result := adapters.RunWithInput(ctx, rules+"\n", "nft", args...)
		if result.ExitCode != 0 {
			return fmt.Errorf("replace Xray routing table: %s", commandResultMessage(result))
		}
	}
	return nil
}
