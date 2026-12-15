package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"pizduk/internal/core"
)

func TestCLIResultUsesHumanOutputInsteadOfJSON(t *testing.T) {
	result := core.Result{
		Status:  core.StatusSuccess,
		Action:  "nginx.status",
		Message: "Status collected",
		Data: map[string]interface{}{
			"active":         false,
			"site_available": "/etc/nginx/sites-available/default",
			"ports":          []int{80, 443},
		},
	}
	var output bytes.Buffer
	printResult(&output, result)
	text := output.String()
	if strings.ContainsAny(text, "{}\"") {
		t.Fatalf("CLI output contains JSON syntax: %q", text)
	}
	for _, expected := range []string{"Status collected", "Active: false", "Site available: /etc/nginx/sites-available/default", "- 80"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("CLI output is missing %q: %q", expected, text)
		}
	}
}

func TestCLIInputRequiredIsNotJSON(t *testing.T) {
	result := core.Result{
		Status: core.StatusInputRequired,
		Action: "cert.new",
		Fields: []core.FieldRequirement{{Name: "domain", Prompt: "Enter a domain name:"}},
	}
	var output bytes.Buffer
	printResult(&output, result)
	if text := output.String(); strings.Contains(text, "{") || !strings.Contains(text, "domain") {
		t.Fatalf("unexpected input prompt: %q", text)
	}
}

func TestCertificateStatusUsesNumberedHumanOutput(t *testing.T) {
	result := core.Result{
		Status:  core.StatusSuccess,
		Action:  "cert.status",
		Message: "Certificates found: 2",
		Data: map[string]interface{}{
			"count": 2,
			"certificates": []map[string]interface{}{
				{
					"name":           "alpha.example.test",
					"issued_at":      "2026-08-12T09:08:07Z",
					"fullchain_path": "/etc/letsencrypt/live/alpha.example.test/fullchain.pem",
					"privkey_path":   "/etc/letsencrypt/live/alpha.example.test/privkey.pem",
				},
				{
					"name":           "zeta.example.test",
					"issued_at":      "2026-09-04T12:34:56Z",
					"fullchain_path": "/etc/letsencrypt/live/zeta.example.test/fullchain.pem",
					"privkey_path":   "/etc/letsencrypt/live/zeta.example.test/privkey.pem",
				},
			},
		},
	}

	var output bytes.Buffer
	printResult(&output, result)
	text := output.String()
	for _, expected := range []string{
		"Certificates found: 2",
		"1. alpha.example.test",
		"Issued at: 2026-08-12 09:08:07 UTC",
		"Fullchain: /etc/letsencrypt/live/alpha.example.test/fullchain.pem",
		"Private key: /etc/letsencrypt/live/alpha.example.test/privkey.pem",
		"2. zeta.example.test",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("certificate status output is missing %q: %q", expected, text)
		}
	}
}

func TestIPStatusUsesStableHumanFieldOrder(t *testing.T) {
	result := core.Result{
		Status: core.StatusSuccess, Action: "ip.status", Message: "Proxy egress IP collected",
		Data: map[string]interface{}{
			"ip": "203.0.113.9", "country": "NL", "region": "North Holland",
			"city": "Amsterdam", "org": "AS64500 Example", "proxy": "http://127.0.0.1:18080",
		},
	}
	var output bytes.Buffer
	printResult(&output, result)
	text := output.String()
	want := []string{"IP: 203.0.113.9", "Country: NL", "Region: North Holland", "City: Amsterdam", "Organization: AS64500 Example"}
	position := -1
	for _, expected := range want {
		next := strings.Index(text, expected)
		if next <= position {
			t.Fatalf("IP status field %q is missing or out of order: %q", expected, text)
		}
		position = next
	}
}

func TestDynamicChoicePromptListsOptionsAndAcceptsNumber(t *testing.T) {
	fields := []core.FieldRequirement{{
		Name: "config", Type: core.InputChoice, Required: true,
		Prompt: "Available Nginx configurations:", Values: []string{"default 1", "default 2"},
	}}
	inputs := map[string]interface{}{}
	reader := bufio.NewReader(strings.NewReader("invalid\n2\n"))
	var output bytes.Buffer
	if err := promptFieldRequirements(&output, reader, fields, inputs); err != nil {
		t.Fatal(err)
	}
	if inputs["config"] != "default 2" {
		t.Fatalf("selected config = %#v", inputs["config"])
	}
	for _, expected := range []string{
		"Available Nginx configurations:", "1. default 1", "2. default 2",
		"Choose an option (1-2):", "Choose a listed number or name.",
	} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("prompt is missing %q: %q", expected, output.String())
		}
	}
}

func TestCLIInputRequiredListsDynamicChoices(t *testing.T) {
	result := core.Result{
		Status: core.StatusInputRequired,
		Fields: []core.FieldRequirement{{
			Name: "config", Prompt: "Available Nginx configurations:", Values: []string{"first", "second"},
		}},
	}
	var output bytes.Buffer
	printResult(&output, result)
	for _, expected := range []string{"1. first", "2. second"} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("input-required output is missing %q: %q", expected, output.String())
		}
	}
}

func TestCLIHelpShowsAliasesAndAcceptsAliasPaths(t *testing.T) {
	registry := core.NewRegistry()
	registry.Add(core.Scenario{
		ID:         "firewall.status",
		CLIPath:    []string{"firewall", "status"},
		CLIAliases: [][]string{{"fw", "status"}},
		Usage:      "pizduk firewall status",
		Title:      "Show firewall status",
		Risk:       core.RiskRead,
	})

	var overview bytes.Buffer
	printHelp(&overview, registry)
	if text := overview.String(); !strings.Contains(text, "aliases: pizduk fw status") {
		t.Fatalf("overview is missing the alias: %q", text)
	}

	var command bytes.Buffer
	printCommandHelp(&command, registry, []string{"fw", "status"}, false)
	if text := command.String(); !strings.Contains(text, "Usage: pizduk firewall status") ||
		!strings.Contains(text, "Aliases: pizduk fw status") || !strings.Contains(text, "Risk: low") {
		t.Fatalf("command help did not resolve the alias: %q", text)
	}
}

func TestCLIHelpAlignsAndColorsItsColumns(t *testing.T) {
	registry := core.NewRegistry()
	cases := []struct {
		command, title, label, color string
		risk                         core.Risk
	}{
		{"docker status", "Show Docker status", "low", ansiGood, core.RiskRead},
		{"docker install", "Install Docker", "mid", ansiBlue, core.RiskChange},
		{"system reboot", "Reboot the server", "high", ansiBad, core.RiskDangerous},
	}
	for _, row := range cases {
		registry.Add(core.Scenario{
			ID: row.command, CLIPath: strings.Fields(row.command), Risk: row.risk, Title: row.title,
			CLIAliases: [][]string{{"legacy", "an-extra-long-command-alias"}, {"legacy", "short"}},
		})
	}
	var plain, colored bytes.Buffer
	printHelp(&plain, registry)
	printHelpWithColor(&colored, registry, true)

	stripANSI := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	if stripped := stripANSI.ReplaceAllString(colored.String(), ""); stripped != plain.String() {
		t.Fatalf("terminal styling changed the layout: %q", stripped)
	}
	riskCol, descriptionCol := -1, -1
	for _, line := range strings.Split(plain.String(), "\n") {
		if strings.HasPrefix(line, "  Commands") {
			riskCol, descriptionCol = strings.Index(line, "Risk"), strings.Index(line, "Description")
		} else if strings.Contains(line, "pizduk legacy ") && len(line) >= riskCol {
			t.Fatalf("alias exceeds the command column: %q", line)
		}
	}
	if riskCol < 0 || descriptionCol <= riskCol {
		t.Fatalf("missing column headers: %q", plain.String())
	}
	for _, row := range cases {
		aligned := false
		for _, line := range strings.Split(plain.String(), "\n") {
			if strings.HasPrefix(line, "    "+row.command+" ") {
				aligned = strings.Index(line, row.label) == riskCol && strings.Index(line, row.title) == descriptionCol
				break
			}
		}
		if !aligned {
			t.Errorf("misaligned row for %q: %q", row.command, plain.String())
		}
		groupIndex := 0
		if strings.HasPrefix(row.command, "system ") {
			groupIndex = 1
		}
		commandColor := rainbowGroupColor(groupIndex, 2)
		want := fmt.Sprintf("%s%-*s%s  %s%-4s%s  %s\n",
			commandColor, riskCol-6, row.command, ansiNeutral, row.color, row.label, ansiNeutral, row.title)
		if !strings.Contains(colored.String(), want) {
			t.Errorf("%q does not use independent command and risk colors", row.command)
		}
	}
}

func TestFramedOutputUsesExactTerminalColorsAndResets(t *testing.T) {
	var output bytes.Buffer
	printFramed(&output, true, func(w io.Writer) {
		fmt.Fprintln(w, colorize(true, toneGood, "Ready"))
		fmt.Fprintln(w, colorize(true, toneBad, "Failed"))
	})

	text := output.String()
	if !strings.HasPrefix(text, ansiNeutral+outputSeparator+"\n") {
		t.Fatalf("colored frame does not start in neutral white: %q", text)
	}
	if !strings.Contains(text, ansiGood+"Ready"+ansiNeutral) {
		t.Fatalf("successful output does not use #62FF8C: %q", text)
	}
	if !strings.Contains(text, ansiBad+"Failed"+ansiNeutral) {
		t.Fatalf("failed output does not use #F83D3D: %q", text)
	}
	if !strings.HasSuffix(text, outputSeparator+"\n"+ansiReset) {
		t.Fatalf("colored frame does not reset the terminal: %q", text)
	}
}

func TestFramedOutputStaysPlainWithoutTerminalColor(t *testing.T) {
	var output bytes.Buffer
	printFramed(&output, false, func(w io.Writer) {
		fmt.Fprintln(w, colorize(false, toneGood, "Ready"))
	})

	want := outputSeparator + "\nReady\n" + outputSeparator + "\n"
	if got := output.String(); got != want || strings.Contains(got, "\x1b[") {
		t.Fatalf("plain framed output = %q, want %q", got, want)
	}
}

func TestLiveCommandOutputStaysAboveBottomProgressLine(t *testing.T) {
	var output bytes.Buffer
	display := newLiveProgress(&output, "system.make_ready", false)
	display.Draw()
	display.Update(3, 2*time.Second)
	_, _ = display.Write([]byte("Get:1 package index\n"))
	display.Finish()

	text := output.String()
	if !strings.Contains(text, "\r\033[2KGet:1 package index\n\r\033[2K[") {
		t.Fatalf("live output was not followed by a redrawn bottom progress line: %q", text)
	}
	if !strings.HasSuffix(text, "\r\033[2K") {
		t.Fatalf("finished progress line was not cleared before the result: %q", text)
	}
}

func TestColoredResultHighlightsSemanticStatuses(t *testing.T) {
	result := core.Result{
		Status:  core.StatusSuccess,
		Message: "Everything is ready",
		Data: map[string]interface{}{
			"active": true,
			"status": "HEALTHY",
		},
		Steps: []core.StepResult{
			{Name: "Configured", Status: "completed"},
			{Name: "Skipped after error", Status: "failed"},
		},
		Error: &core.ErrorInfo{Code: "TEST_FAILURE", Message: "example"},
	}

	var output bytes.Buffer
	printResultWithColor(&output, result, true)
	text := output.String()
	for _, good := range []string{"Everything is ready", "true", "HEALTHY", "[completed] Configured"} {
		if !strings.Contains(text, ansiGood+good+ansiNeutral) {
			t.Fatalf("successful value %q is not green: %q", good, text)
		}
	}
	for _, bad := range []string{"[failed] Skipped after error", "Error: TEST_FAILURE: example"} {
		if !strings.Contains(text, ansiBad+bad+ansiNeutral) {
			t.Fatalf("failed value %q is not red: %q", bad, text)
		}
	}
}
