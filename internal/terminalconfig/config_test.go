package terminalconfig

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromptRoundTripPreservesSurroundingConfiguration(t *testing.T) {
	home := t.TempDir()
	rc := filepath.Join(home, ".bashrc")
	login := filepath.Join(home, ".bash_profile")
	writeTestFile(t, rc, "PS1='previous prompt'", 0640)
	writeTestFile(t, login, "export KEEP=yes\n", 0600)
	options := Options{Feature: "prompt", Enable: true}
	p, err := userPaths(home, options)
	if err != nil {
		t.Fatal(err)
	}
	applyTestPlan(t, p, options)
	if data := readTestFile(t, rc); !strings.Contains(data, "PS1='previous prompt'\n") ||
		!strings.Contains(data, `\[\e[1;31m\]`) || !strings.Contains(data, `\n└─`) {
		t.Fatalf("unexpected Bash configuration: %s", data)
	}
	if _, err := os.Stat(filepath.Join(home, ".profile")); !os.IsNotExist(err) {
		t.Fatalf("an inactive login profile was created: %v", err)
	}
	if repeated := applyTestPlan(t, p, options); len(repeated) != 0 {
		t.Fatalf("second apply writes %d files", len(repeated))
	}
	writeTestFile(t, login, readTestFile(t, login)+"export AFTER=yes\n", 0600)
	options.Enable = false
	applyTestPlan(t, p, options)
	if data := readTestFile(t, rc); data != "PS1='previous prompt'" {
		t.Fatalf("rc was not restored: %q", data)
	}
	if data := readTestFile(t, login); data != "export KEEP=yes\nexport AFTER=yes\n" {
		t.Fatalf("login content lost: %q", data)
	}
	info, err := os.Stat(rc)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("rc mode changed: %v, %v", info, err)
	}
}

func TestEditorResetFindsTheOriginalMicroPathAndRestoresBytes(t *testing.T) {
	home := t.TempDir()
	custom := filepath.Join(home, "custom-micro")
	settings := filepath.Join(custom, "settings.json")
	before := "{\n\t\"clipboard\" : \"terminal\" , \"tabsize\" : 8\n}\n"
	writeTestFile(t, settings, before, 0640)
	options := Options{Feature: "editor", Enable: true, Clipboard: "external", MicroConfig: custom}
	p, err := userPaths(home, options)
	if err != nil {
		t.Fatal(err)
	}
	applyTestPlan(t, p, options)
	if !strings.Contains(readTestFile(t, settings), `"external"`) {
		t.Fatal("clipboard was not configured")
	}
	options.Enable, options.MicroConfig = false, ""
	p, err = userPaths(home, options)
	if err != nil {
		t.Fatal(err)
	}
	applyTestPlan(t, p, options)
	if after := readTestFile(t, settings); after != before {
		t.Fatalf("settings changed after reset: %q", after)
	}
	for _, path := range []string{p.rc, p.login, p.state} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("managed file remains: %s: %v", path, err)
		}
	}
}

func TestEditorResetPreservesLaterMicroChanges(t *testing.T) {
	home := t.TempDir()
	options := Options{Feature: "editor", Enable: true, Clipboard: "internal"}
	p, err := userPaths(home, options)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, p.settings, `{"colorscheme":"default"}`, 0600)
	applyTestPlan(t, p, options)
	writeTestFile(t, p.settings, `{"clipboard":"internal","colorscheme":"monokai","tabsize":8}`, 0600)
	options.Enable = false
	applyTestPlan(t, p, options)
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(readTestFile(t, p.settings)), &data); err != nil {
		t.Fatal(err)
	}
	if data["clipboard"] != nil || data["colorscheme"] != "monokai" || data["tabsize"] != float64(8) {
		t.Fatalf("reset altered unrelated options: %v", data)
	}
}

func TestTerminalPlanRejectsConcurrentEditsBeforeWriting(t *testing.T) {
	home := t.TempDir()
	options := Options{Feature: "prompt", Enable: true}
	p, err := userPaths(home, options)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := p.plan(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, p.login, "export A_CHANGED=1\n", 0600)
	if err := p.apply(changes, true); err == nil {
		t.Fatal("concurrent modification was overwritten")
	}
	if _, err := os.Stat(p.rc); !os.IsNotExist(err) {
		t.Fatalf("rc unexpectedly changed: %v", err)
	}
}

func applyTestPlan(t *testing.T, p paths, options Options) []Change {
	t.Helper()
	changes, err := p.plan(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.apply(changes, true); err != nil {
		t.Fatal(err)
	}
	return changes
}

func writeTestFile(t *testing.T, path, data string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
