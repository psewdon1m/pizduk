package main

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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
