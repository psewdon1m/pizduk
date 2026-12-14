package scenarios

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"pizduk/internal/core"
)

func TestNameMigrationPreservesHistoryAndReadsLegacyRecovery(t *testing.T) {
	ctx := nameMigrationTestContext(t)
	moves := hostNameMoves(ctx.Env)
	writeFile(t, filepath.Join(moves[1].Old, "history.jsonl"), "original history\n")
	writeFile(t, filepath.Join(moves[2].Old, "runs", "original.log"), "original run\n")
	writeFile(t, moves[3].Old, "[sshd]\nenabled=true\n")
	writeFile(t, moves[6].Old, "marker=/run/sindri-nginx-certbot-was-running\n")
	bundle := []byte(`{"schema":"sindri.shutdown-recovery.v1"}`)
	oldBundle := filepath.Join(moves[1].Old, "recovery", "before", "state.json")
	writeFile(t, oldBundle, string(bundle))
	pointer := recoveryPointer{BundlePath: oldBundle, Checksum: fmt.Sprintf("sha256:%x", sha256.Sum256(bundle)), Status: "active"}
	body, err := encodeNameValue(pointer)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(moves[1].Old, "recovery", "active.json"), string(body))
	writeFile(t, filepath.Join(moves[1].Old, "managed-resources.json"), fmt.Sprintf(`{"files":[%q]}`, moves[3].Old))

	unlock, err := core.LockMigrationPath(filepath.Join(moves[1].Old, "operation.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := MigrateName(ctx, ctx.Env, false); !errors.Is(err, core.ErrMigrationBusy) {
		t.Fatalf("operation with old updater running: %v", err)
	}
	unlock()
	if err := MigrateName(ctx, ctx.Env, false); err != nil {
		t.Fatal(err)
	}
	if err := MigrateName(ctx, ctx.Env, false); err != nil {
		t.Fatal(err)
	}
	assertNameFile(t, filepath.Join(moves[1].New, "history.jsonl"), "original history\n")
	assertNameFile(t, filepath.Join(moves[2].New, "runs", "original.log"), "original run\n")
	assertNameFile(t, moves[6].New, "marker=/run/pizduk-nginx-certbot-was-running\n")
	assertNameFile(t, filepath.Join(moves[1].New, "recovery", "before", "state.json"), string(bundle))
	if paths := loadManaged(ctx.Env).Files; len(paths) != 1 || paths[0] != moves[3].New {
		t.Fatalf("unexpected inventory: %v", paths)
	}
	if _, _, result := loadActiveRecovery(ctx.Env); result != nil {
		t.Fatalf("legacy recovery could not be read: %+v", result)
	}
	for _, index := range []int{1, 2, 3, 6} {
		if namePathExists(moves[index].Old) {
			t.Fatalf("legacy path remains: %s", moves[index].Old)
		}
	}
}

func TestNameMigrationRefusesToMergeExistingState(t *testing.T) {
	ctx := nameMigrationTestContext(t)
	moves := hostNameMoves(ctx.Env)
	oldPath, newPath := filepath.Join(moves[1].Old, "history.jsonl"), filepath.Join(moves[1].New, "history.jsonl")
	writeFile(t, oldPath, "legacy")
	writeFile(t, newPath, "canonical")
	if err := MigrateName(ctx, ctx.Env, false); err == nil || !strings.Contains(err.Error(), "destination already exists") {
		t.Fatalf("expected collision, got %v", err)
	}
	assertNameFile(t, oldPath, "legacy")
	assertNameFile(t, newPath, "canonical")
}

func TestNameMigrationRecoversTheJournalAfterAnInterruptedRename(t *testing.T) {
	ctx := nameMigrationTestContext(t)
	moves := hostNameMoves(ctx.Env)
	writeFile(t, filepath.Join(moves[1].Old, "history.jsonl"), "keep this history\n")
	writeFile(t, moves[3].Old, "[sshd]\n")
	plan, err := planNameMigration(ctx, moves)
	if err != nil {
		t.Fatal(err)
	}
	journal := hostPath(ctx.Env, "/var/lib/.pizduk-name-migration.json")
	body, err := encodeNameValue(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(journal, body, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(moves[1].Old, moves[1].New); err != nil {
		t.Fatal(err)
	}
	if err := MigrateName(ctx, ctx.Env, false); err != nil {
		t.Fatal(err)
	}
	assertNameFile(t, filepath.Join(moves[1].New, "history.jsonl"), "keep this history\n")
	assertNameFile(t, moves[3].New, "[sshd]\n")
	if namePathExists(journal) {
		t.Fatal("pending journal was left behind after recovery")
	}
}

func TestNameMigrationTransfersXrayWithoutStoppingTheRoutingRules(t *testing.T) {
	for _, failure := range []string{"", "start xray.service"} {
		t.Run(failure, func(t *testing.T) {
			ctx := nameMigrationTestContext(t)
			state := fakeNameServices(t, ctx)
			moves := hostNameMoves(ctx.Env)
			t.Setenv("FAKE_NAME_FAIL_ONCE", failure)
			err := MigrateName(ctx, ctx.Env, false)
			if failure == "" {
				if err != nil {
					t.Fatal(err)
				}
				assertNameFile(t, filepath.Join(state, "table"), "pizduk_xray\n")
				assertNameFile(t, filepath.Join(state, "account"), "pizduk-xray\n")
				assertNameFile(t, filepath.Join(state, "group"), "pizduk-xray\n")
				assertNameFile(t, filepath.Join(moves[0].New, "xray", "profiles.vless"), "private profile\n")
				if !namePathExists(filepath.Join(state, xrayRoutingServiceName+".enabled")) || namePathExists(filepath.Join(state, oldRoutingUnit+".active")) {
					t.Fatal("Xray routing enablement or lifecycle did not transfer")
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), "injected failure") {
					t.Fatalf("expected failed switch with rollback: %v", err)
				}
				assertNameFile(t, filepath.Join(state, "table"), "sindri_xray\n")
				assertNameFile(t, filepath.Join(state, "account"), "sindri-xray\n")
				assertNameFile(t, filepath.Join(state, "group"), "sindri-xray\n")
				assertNameFile(t, filepath.Join(moves[0].Old, "xray", "profiles.vless"), "private profile\n")
				if namePathExists(hostPath(ctx.Env, xrayRoutingServicePath)) || !namePathExists(filepath.Join(state, xrayServiceName+".active")) {
					t.Fatal("rollback did not restore the legacy unit and proxy")
				}
				if err := MigrateName(ctx, ctx.Env, false); err != nil {
					t.Fatalf("retry after rollback: %v", err)
				}
			}
			if namePathExists(hostPath(ctx.Env, "/var/lib/.pizduk-name-migration.json")) ||
				namePathExists(hostPath(ctx.Env, "/run/systemd/system/"+oldRoutingUnit+".d/90-pizduk-name-migration.conf")) {
				t.Fatal("migration did not finish cleaning up")
			}
		})
	}
}

func nameMigrationTestContext(t *testing.T) core.Context {
	t.Helper()
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		t.Skip("requires a root Linux test container")
	}
	root := t.TempDir()
	return core.Context{Context: context.Background(), Env: core.Environment{
		HostRoot: root, DataDir: filepath.Join(root, "var/lib/pizduk"),
		ConfigDir: filepath.Join(root, "etc/pizduk"), LogDir: filepath.Join(root, "var/log/pizduk"),
	}}
}

func assertNameFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s: got %q, want %q (%v)", path, got, want, err)
	}
}

func fakeNameServices(t *testing.T, ctx core.Context) string {
	t.Helper()
	assertLegacy, err := os.ReadFile(hostPath(ctx.Env, xraySystemdServicePath))
	if err == nil || len(assertLegacy) != 0 {
		t.Fatal("unexpected existing Xray fixture")
	}
	if err := installXrayServiceFiles(ctx); err != nil {
		t.Fatal(err)
	}
	replace := strings.NewReplacer("pizduk", "sindri", "Pizduk", "Sindri")
	for _, paths := range [][2]string{{xraySystemdServicePath, xraySystemdServicePath}, {xrayRoutingServicePath, oldRoutingServicePath}, {xrayRoutingScriptPath, oldRoutingScriptPath}} {
		current := hostPath(ctx.Env, paths[0])
		body, err := os.ReadFile(current)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(current); err != nil {
			t.Fatal(err)
		}
		writeFile(t, hostPath(ctx.Env, paths[1]), replace.Replace(string(body)))
	}
	if err := os.Chmod(hostPath(ctx.Env, oldRoutingScriptPath), 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, hostPath(ctx.Env, oldXrayMarkerPath), `{"schema":1,"owner":"sindri"}`)
	writeFile(t, hostPath(ctx.Env, "/etc/sindri/xray/profiles.vless"), "private profile\n")
	state, fake := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(state, "account"), oldXrayUser+"\n")
	writeFile(t, filepath.Join(state, "group"), oldXrayUser+"\n")
	writeFile(t, filepath.Join(state, "table"), oldXrayTable+"\n")
	for _, marker := range []string{oldRoutingUnit + ".active", oldRoutingUnit + ".enabled", xrayServiceName + ".active"} {
		writeFile(t, filepath.Join(state, marker), "active\n")
	}
	t.Setenv("FAKE_NAME_STATE", state)
	t.Setenv("FAKE_NAME_HOST", ctx.Env.HostRoot)
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	script := `#!/bin/sh
set -eu
cd "$FAKE_NAME_STATE"
case $(basename "$0") in
  id)
    test "$2" = "$(cat account)"
    case "$1" in -u) echo 978;; -g) echo 979;; esac ;;
  getent)
    case "$1" in passwd) test "$2" = "$(cat account)";; group) test "$2" = "$(cat group)";; esac ;;
  groupmod) test "$3" = "$(cat group)"; echo "$2" > group ;;
  usermod) test "$3" = "$(cat account)"; echo "$2" > account ;;
  nft)
    case "$1 $2" in
      '-n list'|'list table')
        name=$(cat table)
        [ "$name" = "$4" ] || [ "$name" = "${5:-}" ] || { echo 'No such file or directory' >&2; exit 1; }
        printf 'table inet %s {\n chain output { }\n}\n' "$name" ;;
      '-c -f') cat >/dev/null ;;
      '-f -')
        rules=$(cat)
        echo "$rules" | grep -F "delete table inet $(cat table)" >/dev/null
        echo "$rules" | sed -n 's/^table inet \([^ ]*\) {$/\1/p' > table
        test -s table ;;
      *) exit 1 ;;
    esac ;;
  systemctl)
    case "$1" in
      daemon-reload) ;;
      is-active) test -f "$3.active" ;;
      is-enabled) if [ -f "$2.enabled" ]; then echo enabled; else echo disabled; exit 1; fi ;;
      start)
        if [ "${FAKE_NAME_FAIL_ONCE:-}" = "$*" ] && [ ! -f failed ]; then
          touch failed
          echo 'injected failure' >&2
          exit 1
        fi
        test -s table
        touch "$2.active" ;;
      stop)
        if [ "$2" != xray.service ]; then
          test -f "$FAKE_NAME_HOST/run/systemd/system/$2.d/90-pizduk-name-migration.conf"
        fi
        rm -f "$2.active" ;;
      enable) touch "$2.enabled" ;;
      disable) rm -f "$2.enabled" ;;
    esac ;;
esac
`
	for _, executable := range []string{"nft", "systemctl", "getent", "id", "groupmod", "usermod"} {
		if err := os.WriteFile(filepath.Join(fake, executable), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	return state
}
