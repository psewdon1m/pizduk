package scenarios

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"pizduk/internal/core"
)

func TestFail2banLifecycleAndConfirmation(t *testing.T) {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		t.Skip("requires a root Linux test environment")
	}
	env := testEnvironment(t)
	state := filepath.Join(env.DataDir, "fake-state")
	t.Setenv("FAKE_STATE_DIR", state)
	t.Setenv("PATH", installFakeSystemCommands(t)+string(os.PathListSeparator)+os.Getenv("PATH"))
	writeFile(t, hostPath(env, "/etc/os-release"), "ID=ubuntu\nVERSION_ID=24.04\n")
	sshdConfig := hostPath(env, "/etc/ssh/sshd_config")
	writeFile(t, sshdConfig, "Port 2222\n")
	registry := NewRegistry(env.Version, env.ProtocolVersion, env.BuildID)
	execute := func(command string, inputs map[string]interface{}) core.Result {
		return core.Execute(context.Background(), registry, env, core.Request{
			Action: "firewall.fail2ban." + command, Inputs: inputs, Source: "test",
		})
	}

	status := execute("status", nil)
	assertResult(t, "inactive status", status, core.StatusSuccess)
	if status.Data["service_state"] != "inactive" || status.Data["sshd_active"] != false {
		t.Fatalf("unexpected inactive status: %#v", status.Data)
	}
	enabled := execute("on", nil)
	assertResult(t, "first enable", enabled, core.StatusSuccess)
	if !enabled.Changed {
		t.Fatal("Fail2ban activation did not report a change")
	}
	profilePath := hostPath(env, fail2banJailPath)
	profile, err := os.ReadFile(profilePath)
	if err != nil || !bytes.Equal(profile, fail2banSSHDJail([]int{2222})) {
		t.Fatalf("on did not install the shared SSH profile: %q, %v", profile, err)
	}
	managed := loadManaged(env)
	if !containsString(managed.Files, profilePath) || !containsString(managed.Services, fail2banUnitName) {
		t.Fatalf("Fail2ban resources were not tracked: %#v", managed)
	}
	repeated := execute("on", nil)
	assertResult(t, "repeat enable", repeated, core.StatusSuccess)
	if repeated.Changed {
		t.Fatal("repeated enable changed an already active profile")
	}
	status = execute("status", nil)
	assertResult(t, "active status", status, core.StatusSuccess)
	jails, _ := status.Data["jails"].([]string)
	if status.Data["sshd_active"] != true || !slices.Equal(jails, []string{"sshd", "nginx-http-auth"}) {
		t.Fatalf("unexpected active jails: %#v", status.Data)
	}

	writeFile(t, filepath.Join(state, "banlist-sshd"), "192.0.2.20\n2001:db8::1\n")
	writeFile(t, filepath.Join(state, "banlist-nginx-http-auth"), "192.0.2.20\n")
	assertResult(t, "reload", execute("reload", nil), core.StatusSuccess)
	banlist := execute("banlist", nil)
	assertResult(t, "default banlist", banlist, core.StatusSuccess)
	addresses, _ := banlist.Data["banned_ips"].([]string)
	if !slices.Equal(addresses, []string{"192.0.2.20", "2001:db8::1"}) {
		t.Fatalf("reload did not preserve the ban list: %#v", banlist.Data)
	}
	target := map[string]interface{}{"ip": "2001:db8:0:0::1"}
	unbanned := execute("unban", target)
	assertResult(t, "unban", unbanned, core.StatusSuccess)
	if !unbanned.Changed || unbanned.Data["ip"] != "2001:db8::1" {
		t.Fatalf("unexpected unban result: %#v", unbanned)
	}
	missing := execute("unban", target)
	assertResult(t, "repeat unban", missing, core.StatusSuccess)
	if missing.Changed {
		t.Fatal("unbanning an absent address reported a change")
	}
	other := execute("unban", map[string]interface{}{"ip": "192.0.2.20", "jail": "nginx-http-auth"})
	assertResult(t, "unban from a named jail", other, core.StatusSuccess)
	defaultAfter := execute("banlist", nil)
	if !other.Changed || defaultAfter.Data["count"] != 1 {
		t.Fatalf("targeted unban affected the default jail: %#v, %#v", other, defaultAfter)
	}

	writeFile(t, sshdConfig, "Port 2200\n")
	writeFile(t, filepath.Join(state, "fail2ban-invalid"), "")
	assertResult(t, "invalid reload", execute("reload", nil), core.StatusFailed)
	assertResult(t, "invalid profile activation", execute("on", nil), core.StatusFailed)
	baseline, err := os.ReadFile(profilePath)
	if err != nil || !bytes.Equal(profile, baseline) {
		t.Fatalf("invalid profile replaced the previous one: %q, %v", baseline, err)
	}
	if err := os.Remove(filepath.Join(state, "fail2ban-invalid")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(state, "fail2ban-fail-reload-once"), "")
	assertResult(t, "failed live reload", execute("on", nil), core.StatusFailed)
	baseline, err = os.ReadFile(profilePath)
	if err != nil || !bytes.Equal(profile, baseline) {
		t.Fatalf("failed live reload did not restore the profile: %q, %v", baseline, err)
	}

	approval := execute("off", nil)
	assertResult(t, "off without confirmation", approval, core.StatusApprovalRequired)
	calls, err := os.ReadFile(filepath.Join(state, "fail2ban-systemctl-calls"))
	if err != nil || strings.Contains(string(calls), "disable --now") {
		t.Fatalf("off touched the daemon before approval: %q, %v", calls, err)
	}
	disabled := core.Execute(context.Background(), registry, env, core.Request{
		Action:   "firewall.fail2ban.off",
		Approval: &core.Approval{ApprovalID: approval.ApprovalID, PlanHash: approval.PlanHash},
		Source:   "test",
	})
	assertResult(t, "off with confirmation", disabled, core.StatusSuccess)
	status = execute("status", nil)
	assertResult(t, "disabled status", status, core.StatusSuccess)
	if !disabled.Changed || status.Data["service_state"] != "inactive" || status.Data["unit_file_state"] != "disabled" {
		t.Fatalf("Fail2ban is not disabled: %#v, %#v", disabled, status)
	}
	if _, err := os.Stat(profilePath); err != nil {
		t.Fatalf("off removed the managed profile: %v", err)
	}
}

func TestFail2banUnbanValidatesInputsBeforeDryRun(t *testing.T) {
	registry := NewRegistry("test", "1", "test")
	for _, tc := range []struct {
		ip, jail, code string
	}{
		{"all", "sshd", "FAIL2BAN_IP_INVALID"},
		{"fe80::1%eth0", "sshd", "FAIL2BAN_IP_INVALID"},
		{"192.0.2.20/24", "sshd", "FAIL2BAN_IP_INVALID"},
		{"192.0.2.20", "--all", "FAIL2BAN_JAIL_INVALID"},
	} {
		result := core.Execute(context.Background(), registry, testEnvironment(t), core.Request{
			Action: "firewall.fail2ban.unban", Test: true,
			Inputs: map[string]interface{}{"ip": tc.ip, "jail": tc.jail},
		})
		if result.Error == nil || result.Error.Code != tc.code {
			t.Errorf("%s in %s: got %#v, want %s", tc.ip, tc.jail, result, tc.code)
		}
	}
}
