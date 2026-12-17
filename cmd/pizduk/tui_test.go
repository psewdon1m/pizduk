package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"pizduk/internal/core"
	"pizduk/internal/scenarios"
)

func TestTUIGroupsAndNavigationUseCanonicalCommands(t *testing.T) {
	registry := scenarios.NewRegistry("test", "1", "test")
	model := newTUI(context.Background(), registry, core.Environment{}, false)
	count := 0
	for index, group := range model.groups {
		count += len(group.commands)
		if group.name == "service" {
			model.groupIndex = index
		}
	}
	if len(model.groups) != 10 || count != len(registry.All()) {
		t.Fatalf("TUI contains %d groups and %d commands", len(model.groups), count)
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	for index, command := range model.groups[model.groupIndex].commands {
		if command.ID == "meta.version" {
			model.commandIndex = index
		}
	}
	run := model.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	if run == nil || model.screen != tuiRunning || model.request.Action != "meta.version" {
		t.Fatalf("unexpected request %#v", model.request)
	}
	model.finish(core.Result{Action: "meta.version", Status: core.StatusSuccess, Data: map[string]interface{}{
		"version": "test", "protocol_version": "1", "platform": "linux/amd64", "build": "test",
	}})
	if view := model.View().Content; !strings.Contains(view, "Pizduk test") {
		t.Fatalf("version result missing from view: %s", view)
	}
	model.key(tea.KeyPressMsg{Code: tea.KeyEsc})
	model.key(tea.KeyPressMsg{Code: tea.KeyEsc})
	if model.screen != tuiGroups || model.groups[model.groupIndex].name != "service" {
		t.Fatal("Esc did not return to the selected group")
	}
}

func TestTUIApprovalAndSecretEntry(t *testing.T) {
	registry := scenarios.NewRegistry("test", "1", "test")
	model := newTUI(context.Background(), registry, core.Environment{}, false)
	press := func(key rune) tea.Cmd { return model.key(tea.KeyPressMsg{Code: key}) }
	typeText := func(s string) { model.key(tea.KeyPressMsg{Text: s}) }
	addUser, _ := registry.FindAction("user.add")
	model.selectCommand(addUser)
	typeText("fixture")
	press(tea.KeyEnter)
	typeText("private-value")
	lines, _ := model.viewForm(16)
	if strings.Contains(strings.Join(lines, "\n"), "private-value") {
		t.Fatal("password was rendered in the terminal")
	}
	press(tea.KeyEsc)
	if model.request.Inputs != nil || model.value != nil {
		t.Fatal("cancelled form retained its inputs")
	}

	reboot, _ := registry.FindAction("system.reboot")
	model.selectCommand(reboot)
	model.finish(core.Result{Action: reboot.ID, Status: core.StatusApprovalRequired, ApprovalID: "approval", PlanHash: "hash"})
	if cmd := press(tea.KeyEnter); cmd != nil || model.screen != tuiApproval {
		t.Fatal("empty confirmation started a high-risk command")
	}
	typeText("yes")
	if cmd := press(tea.KeyEnter); cmd == nil || model.screen != tuiRunning ||
		model.request.Approval.ApprovalID != "approval" || model.request.Approval.PlanHash != "hash" {
		t.Fatal("matching confirmation did not submit the executor's approval")
	}
}

func TestTUIMenuTopbarSelectionAndDetails(t *testing.T) {
	registry := scenarios.NewRegistry("test", "1", "test")
	model := newTUI(context.Background(), registry, core.Environment{Version: "test"}, true)
	model.hostname, model.color = "test-host", true
	for _, group := range model.groups {
		if tuiGroupDescriptions[group.name] == "" {
			t.Fatalf("missing details for %s", group.name)
		}
	}
	model.groupIndex = slices.IndexFunc(model.groups, func(group tuiGroup) bool { return group.name == "firewall" })
	view := model.View().Content
	if !strings.HasPrefix(view, " "+ansiNeutral+"Pizduk") || !strings.Contains(view, tuiSelected+"› firewall") ||
		!strings.Contains(ansi.Strip(view), "Test mode  │  vtest  │  test-host") ||
		!strings.Contains(view, ansiNeutral+tuiGroupDescriptions["firewall"]) {
		t.Fatalf("missing topbar, selection or group details in %q", view)
	}

	model.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	commands := model.groups[model.groupIndex].commands
	model.commandIndex = slices.IndexFunc(commands, func(command core.Scenario) bool { return command.ID == "firewall.enable" })
	model.key(tea.KeyPressMsg{Code: tea.KeyDown})
	view = model.View().Content
	lines := strings.Split(view, "\n")
	if !strings.Contains(view, tuiSelected+"› open"+ansiReset) || !strings.Contains(view, ansiNeutral+"  on ") ||
		!strings.Contains(view, ansiGood+"low") || !strings.Contains(view, ansiBlue+"mid") ||
		!strings.Contains(view, ansiBad+"high") || !strings.Contains(view, ansiBlue+"──") {
		t.Fatalf("incorrect command selection or risk styling in %q", view)
	}
	if !strings.Contains(lines[len(lines)-3], ansiNeutral+"Add an allow rule to UFW.") {
		t.Fatalf("selected command's description did not move to the footer in %q", view)
	}

	model.color = false
	model.width, model.height = 20, 9
	view = model.View().Content
	lines = strings.Split(view, "\n")
	if len(lines) != model.height || strings.Contains(view, "\x1b") || !strings.Contains(view, "› open") ||
		!strings.Contains(view, "mid") || !strings.Contains(view, "Add an allow") {
		t.Fatalf("compact menu lost the selection, risk or details in %q", view)
	}
	for _, line := range lines {
		if ansi.StringWidth(line) >= model.width {
			t.Fatalf("compact menu line wraps at the terminal edge: %q", line)
		}
	}
}
