package scenarios

import (
	"context"
	"slices"
	"strings"
	"testing"

	"pizduk/internal/core"
)

func TestProductionCLICommandGroups(t *testing.T) {
	registry := NewRegistry("test", "1", "test")
	groups := []struct {
		name, aliases string
		commands      map[string]string
	}{
		{"service", "serv", map[string]string{
			"status": "meta.status", "help": "meta.help", "history": "meta.history",
			"version": "meta.version", "update": "meta.update", "init": "system.init",
		}},
		{"system", "sys", map[string]string{
			"make_it_ready": "system.make_ready", "reboot": "system.reboot", "status": "system.info",
			"ssh password off": "system.ssh_password_off",
		}},
		{"certification", "cert", map[string]string{
			"status": "cert.status", "new": "cert.new", "cp": "cert.copy", "delete": "cert.delete",
		}},
		{"firewall", "fw", map[string]string{
			"status": "firewall.status", "open": "firewall.open", "close": "firewall.close",
			"on": "firewall.enable", "off": "firewall.disable",
			"fail2ban status": "firewall.fail2ban.status", "fail2ban on": "firewall.fail2ban.on",
			"fail2ban off": "firewall.fail2ban.off", "fail2ban banlist": "firewall.fail2ban.banlist",
			"fail2ban reload": "firewall.fail2ban.reload", "fail2ban unban": "firewall.fail2ban.unban",
		}},
		{"docker", "dck", map[string]string{
			"clean": "docker.clean", "down": "docker.down", "install": "docker.install",
			"logs": "docker.logs", "up": "docker.up", "uninstall": "docker.uninstall", "status": "docker.info",
		}},
		{"customization", "cust", map[string]string{
			"editor micro": "editor.micro", "editor reset": "editor.reset",
			"prompt kali": "prompt.kali", "prompt reset": "prompt.reset",
		}},
		{"emergency", "emrg", map[string]string{
			"audit": "system.doctor", "shutdown": "system.shutdown",
			"recovery": "system.recovery", "exterminatus": "system.exterminatus",
		}},
		{"xray", "", map[string]string{
			"config": "xray.config", "install": "xray.install", "uninstall": "xray.uninstall",
			"status": "xray.status", "on": "xray.on", "off": "xray.off", "get_geo": "geo.get", "ip status": "ip.status",
		}},
		{"users", "usr", map[string]string{
			"add": "user.add", "delete": "user.delete", "password_change": "user.password_change",
			"add ssh": "user.ssh_key_add", "status": "user.status",
		}},
		{"nginx", "ngnx ngnix", map[string]string{
			"install": "nginx.install", "uninstall": "nginx.uninstall", "conf": "nginx.config_edit",
			"reload": "nginx.reload", "status": "nginx.status", "on": "nginx.start", "off": "nginx.stop",
		}},
	}
	count := 0
	for _, group := range groups {
		count += len(group.commands)
		for _, name := range append([]string{group.name}, strings.Fields(group.aliases)...) {
			items := registry.FindCLIGroup([]string{name})
			if len(items) != len(group.commands) {
				t.Errorf("%s: got %d commands, want %d", name, len(items), len(group.commands))
			}
			for suffix, action := range group.commands {
				path := strings.Fields(name + " " + suffix)
				canonical := strings.Fields(group.name + " " + suffix)
				match, remaining, ok := registry.MatchCLI(path)
				if !ok || len(remaining) != 0 || match.Scenario.ID != action || !slices.Equal(match.Scenario.CLIPath, canonical) {
					t.Errorf("%s: got action %q, path %q, remaining %q; want %q at %q", strings.Join(path, " "), match.Scenario.ID, match.Scenario.CLIPath, remaining, action, canonical)
				}
			}
		}
	}
	if got := len(registry.All()); got != count {
		t.Errorf("registry has %d commands, want %d", got, count)
	}
}

func TestLegacyCLIPathsStillResolve(t *testing.T) {
	registry := NewRegistry("test", "1", "test")
	cases := map[string]string{
		"help": "meta.help", "--help": "meta.help", "-h": "meta.help",
		"version": "meta.version", "history": "meta.history", "update": "meta.update", "init": "system.init",
		"info": "system.info", "doctor": "system.doctor", "make_it_ready": "system.make_ready",
		"mir": "system.make_ready", "system mir": "system.make_ready", "sys mir": "system.make_ready",
		"reboot": "system.reboot", "shutdown": "system.shutdown", "recovery": "system.recovery", "exterminatus": "system.exterminatus",
		"editor micro": "editor.micro", "editor reset": "editor.reset", "prompt kali": "prompt.kali", "prompt reset": "prompt.reset",
		"docker info": "docker.info", "nginx start": "nginx.start", "nginx stop": "nginx.stop",
		"geo get": "geo.get", "ip status": "ip.status",
		"user add": "user.add", "user delete": "user.delete", "password_change": "user.password_change",
	}
	for cli, action := range cases {
		match, remaining, ok := registry.MatchCLI(strings.Fields(cli))
		if !ok || len(remaining) != 0 || match.Scenario.ID != action {
			t.Errorf("%s: got action %q with remaining arguments %q, want %q", cli, match.Scenario.ID, remaining, action)
		}
	}
}

func TestMachineHelpExposesCanonicalCLIWithoutChangingActionIDs(t *testing.T) {
	env := testEnvironment(t)
	result := core.Execute(context.Background(), NewRegistry(env.Version, env.ProtocolVersion, env.BuildID), env, core.Request{Action: "meta.help"})
	commands, ok := result.Data["commands"].([]map[string]interface{})
	if !ok || result.Status != core.StatusSuccess {
		t.Fatalf("unexpected machine help result: %#v", result)
	}
	for _, command := range commands {
		if command["action"] == "system.doctor" {
			path, _ := command["cli_path"].([]string)
			if command["group"] != "Emergency" || !slices.Equal(path, []string{"emergency", "audit"}) {
				t.Fatalf("unexpected metadata for system.doctor: %#v", command)
			}
			return
		}
	}
	t.Fatal("machine help omitted system.doctor")
}

func TestProductionRegistryCLIAliases(t *testing.T) {
	registry := NewRegistry("test", "1", "test")
	cases := []struct {
		name       string
		args       []string
		action     string
		positional []string
	}{
		{name: "make ready", args: []string{"mir"}, action: "system.make_ready"},
		{name: "firewall status", args: []string{"fw", "status"}, action: "firewall.status"},
		{name: "firewall on", args: []string{"fw", "on"}, action: "firewall.enable"},
		{name: "firewall off", args: []string{"fw", "off"}, action: "firewall.disable"},
		{name: "firewall open", args: []string{"fw", "open", "443", "tcp"}, action: "firewall.open", positional: []string{"443", "tcp"}},
		{name: "firewall close", args: []string{"fw", "close", "53", "udp"}, action: "firewall.close", positional: []string{"53", "udp"}},
		{name: "fail2ban bans", args: []string{"fw", "fail2ban", "bans", "nginx-http-auth"}, action: "firewall.fail2ban.banlist", positional: []string{"nginx-http-auth"}},
		{name: "fail2ban bans with full group", args: []string{"firewall", "fail2ban", "bans"}, action: "firewall.fail2ban.banlist"},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			match, positional, ok := registry.MatchCLI(test.args)
			if !ok {
				t.Fatalf("alias did not match: %v", test.args)
			}
			if match.Scenario.ID != test.action {
				t.Fatalf("action = %q, want %q", match.Scenario.ID, test.action)
			}
			if !equalStringSlices(positional, test.positional) {
				t.Fatalf("positional arguments = %#v, want %#v", positional, test.positional)
			}
		})
	}
}

func TestGeoGetRequestsContainerAndAcceptsItPositionally(t *testing.T) {
	registry := NewRegistry("test", "1", "test")
	match, positional, ok := registry.MatchCLI([]string{"geo", "get", "custom-node"})
	if !ok || match.Scenario.ID != "geo.get" {
		t.Fatalf("geo get did not match: %#v, %v", match, ok)
	}
	inputs := core.PositionalInputs(match.Scenario, positional)
	if inputs["container"] != "custom-node" {
		t.Fatalf("container input = %#v", inputs["container"])
	}

	missing := core.Execute(context.Background(), registry, testEnvironment(t), core.Request{
		Action: "geo.get", Test: true, Source: "test",
	})
	if missing.Status != core.StatusInputRequired || len(missing.Fields) != 1 {
		t.Fatalf("missing container result = %#v", missing)
	}
	if missing.Fields[0].Name != "container" || missing.Fields[0].Prompt != "Enter the Docker container name:" {
		t.Fatalf("unexpected container prompt: %#v", missing.Fields[0])
	}
}

func TestCertStatusMatchesCLIAndIsReadOnly(t *testing.T) {
	registry := NewRegistry("test", "1", "test")
	match, positional, ok := registry.MatchCLI([]string{"cert", "status"})
	if !ok || match.Scenario.ID != "cert.status" {
		t.Fatalf("cert status did not match: %#v, %v", match, ok)
	}
	if !match.Scenario.ReadOnly || match.Scenario.Risk != core.RiskRead {
		t.Fatalf("cert status is not read-only: %#v", match.Scenario)
	}
	if len(positional) != 0 {
		t.Fatalf("cert status positional arguments = %#v", positional)
	}
}

func TestProxyCommandsMatchExpectedCLIPaths(t *testing.T) {
	registry := NewRegistry("test", "1", "test")
	cases := map[string]string{
		"ip status": "ip.status", "xray install": "xray.install", "xray status": "xray.status",
		"xray config": "xray.config", "xray on": "xray.on", "xray off": "xray.off",
		"xray uninstall": "xray.uninstall", "nginx uninstall": "nginx.uninstall",
	}
	for cli, action := range cases {
		match, _, ok := registry.MatchCLI(strings.Fields(cli))
		if !ok || match.Scenario.ID != action {
			t.Fatalf("%s matched %#v, want %s", cli, match, action)
		}
	}
}

func equalStringSlices(left []string, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
