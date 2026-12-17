package main

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"pizduk/internal/core"
)

const tuiSelected = "\x1b[1m" + ansiBlue

var tuiGroupDescriptions = map[string]string{
	"certification": "Inspect, issue, copy and delete TLS certificates.",
	"customization": "Set up or restore the Micro editor and the Kali-style Bash prompt.",
	"docker":        "Install and manage Docker, and inspect containers and their logs.",
	"emergency":     "Run diagnostics, shut down, recover or decommission the server.",
	"firewall":      "Manage UFW rules and SSH protection with Fail2ban.",
	"nginx":         "Manage Nginx and edit its site configurations.",
	"service":       "Check Pizduk status and version, view the history and manage updates.",
	"system":        "Inspect, prepare or reboot the server.",
	"users":         "Add and remove user accounts or change their passwords.",
	"xray":          "Manage Xray and check proxy status, GeoIP data and the public IP.",
}

func (m *tuiModel) View() tea.View {
	view := tea.NewView(m.viewContent())
	view.AltScreen = true
	return view
}

func (m *tuiModel) viewContent() string {
	if m.width < 20 || m.height < 9 {
		return m.white(ansi.Truncate("Enlarge the terminal", max(1, m.width-1), ""))
	}
	width := m.width - 2
	rule := m.paint(ansiBlue, strings.Repeat("─", width))
	lines := append(m.viewTopbar(), rule, "")
	details := m.menuDetails(width)
	body, footer := m.viewBody(m.resultHeight() - len(details))
	lines = append(lines, body...)
	for len(lines) < m.height-2-len(details) {
		lines = append(lines, "")
	}
	lines = append(lines, rule)
	lines = append(lines, details...)
	lines = append(lines, footer)
	for i, line := range lines {
		if line != "" {
			lines[i] = " " + m.white(ansi.Truncate(line, width, "…"))
		}
	}
	return strings.Join(lines, "\n")
}

func (m *tuiModel) viewTopbar() []string {
	breadcrumb := "Command groups"
	if m.screen != tuiGroups {
		group := m.groups[m.groupIndex]
		breadcrumb = strings.ToUpper(group.name)
		if m.screen != tuiCommands {
			breadcrumb += m.paint(ansiBlue, " / ") + strings.Join(group.commands[m.commandIndex].CLIPath[1:], " ")
		}
	}
	var status []string
	if m.test {
		status = append(status, "Test mode")
	}
	if m.env.Version != "" {
		status = append(status, "v"+safeTUILine(m.env.Version))
	}
	if m.hostname != "" {
		status = append(status, safeTUILine(m.hostname))
	}
	return []string{"Pizduk" + m.paint(ansiBlue, " / ") + breadcrumb, strings.Join(status, m.paint(ansiBlue, "  │  "))}
}

func (m *tuiModel) menuDetails(width int) []string {
	var description string
	switch m.screen {
	case tuiGroups:
		if len(m.groups) > 0 {
			description = tuiGroupDescriptions[m.groups[m.groupIndex].name]
		}
	case tuiCommands:
		command := m.groups[m.groupIndex].commands[m.commandIndex]
		description = command.Description
		if description == "" {
			description = command.Title
		}
	default:
		return nil
	}
	rows := 2
	if width < 48 {
		rows = 3
	}
	rows = min(rows, max(1, m.height-8))
	details := make([]string, rows)
	wrapped := strings.Split(ansi.Wrap(safeTUILine(description), width, ""), "\n")
	copy(details, wrapped)
	if len(wrapped) > rows {
		details[rows-1] = ansi.Truncate(details[rows-1]+"…", width, "…")
	}
	return details
}

func (m *tuiModel) viewBody(height int) ([]string, string) {
	switch m.screen {
	case tuiGroups:
		return m.menu(len(m.groups), m.groupIndex, height, func(i int) (string, string) {
			return m.groups[i].name, ""
		}), "↑ / ↓ Move   Enter Open   Esc Exit"
	case tuiCommands:
		commands := m.groups[m.groupIndex].commands
		nameWidth := 0
		for _, command := range commands {
			nameWidth = max(nameWidth, ansi.StringWidth(strings.Join(command.CLIPath[1:], " ")))
		}
		// Reserve two cells for the marker, two for the gap and four for risk.
		nameWidth = min(nameWidth, m.width-10)
		return m.menu(len(commands), m.commandIndex, height, func(i int) (string, string) {
			item := commands[i]
			name := ansi.Truncate(strings.Join(item.CLIPath[1:], " "), nameWidth, "…")
			padding := strings.Repeat(" ", nameWidth-ansi.StringWidth(name)+2)
			risk, color := cliRiskLabel(item.Risk)
			return name, padding + m.paint(color, risk)
		}), "↑ / ↓ Move   Enter Select   Esc Back"
	case tuiInputs, tuiApproval:
		return m.viewForm(height)
	case tuiRunning:
		blocks := min(34, m.width-6)
		done := blocks * m.progress.Completed / max(1, m.progress.Total)
		elapsed := time.Since(m.started)
		spin := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		frame := int(elapsed/(120*time.Millisecond)) % len(spin)
		bar := m.paint(ansiBlue, strings.Repeat("━", done)+strings.Repeat("─", blocks-done))
		return []string{bar, fmt.Sprintf("%c  %s", spin[frame], safeTUILine(m.progress.Stage)),
			"Elapsed " + elapsed.Truncate(time.Second).String()}, "Running command"
	case tuiResult:
		lines := m.resultLines()
		offset := m.resultOffset(lines)
		return lines[offset:min(len(lines), offset+height)], "↑ / ↓ Scroll   Esc Back"
	}
	return nil, ""
}

func (m *tuiModel) menu(count, selected, height int, label func(int) (name, suffix string)) []string {
	start := max(0, min(selected-height/2, count-height))
	lines := make([]string, 0, height)
	for i := start; i < min(count, start+height); i++ {
		name, suffix := label(i)
		if i == selected {
			lines = append(lines, m.paint(tuiSelected, "› "+name)+suffix)
		} else {
			lines = append(lines, "  "+name+suffix)
		}
	}
	return lines
}

func (m *tuiModel) viewForm(height int) ([]string, string) {
	spec := m.fields[m.fieldIndex].spec
	prompt := spec.Prompt
	if prompt == "" {
		prompt = humanLabel(spec.Name)
	}
	if m.screen == tuiInputs && !spec.Required {
		prompt += "  (optional)"
		if spec.Default != nil && len(m.choices) == 0 {
			prompt += "  ·  default " + fmt.Sprint(spec.Default)
		}
	}
	prompt = safeTUILine(prompt)
	if m.screen == tuiApproval {
		prompt = m.paint(ansiBad, "High risk") + "  ·  " + prompt
	}
	var lines []string
	footer := "Enter Continue   Esc Back"
	if len(m.choices) != 0 {
		lines = append([]string{prompt}, m.menu(len(m.choices), m.choiceIndex, height-1, func(i int) (string, string) {
			return safeTUILine(m.choices[i]), ""
		})...)
		return lines, "↑ / ↓ Move   " + footer
	}

	before, after := string(m.value[:m.cursor]), string(m.value[m.cursor:])
	if spec.Secret || spec.Type == core.InputSecret {
		before = strings.Repeat("•", m.cursor)
		after = strings.Repeat("•", len(m.value)-m.cursor)
	}
	width := m.width - 5
	if overflow := ansi.StringWidth(before) - max(4, width*2/3); overflow > 0 {
		before = ansi.TruncateLeft(before, overflow, "…")
	}
	lines = append(lines, prompt, "› "+before+m.paint(ansiBlue, "▏")+after)
	if m.inputError != "" && len(lines) < height {
		lines = append(lines, safeTUILine(m.inputError))
	}
	if m.screen == tuiApproval && len(m.approvalPlan) > 0 && len(lines) < height {
		room := height - len(lines)
		offset := max(0, min(m.scroll, len(m.approvalPlan)-room))
		for _, step := range m.approvalPlan[offset:min(len(m.approvalPlan), offset+room)] {
			lines = append(lines, "• "+safeTUILine(step.Name))
		}
		footer = "↑ / ↓ Plan   Enter Confirm   Esc Back"
	}
	return lines, footer
}

func (m *tuiModel) resultHeight() int {
	return max(1, m.height-6)
}

func (m *tuiModel) resultLines() []string {
	return strings.Split(ansi.Hardwrap(m.result, max(1, m.width-2), true), "\n")
}

func (m *tuiModel) resultOffset(lines []string) int {
	return max(0, min(m.scroll, len(lines)-m.resultHeight()))
}

func (m *tuiModel) paint(ansiColor, text string) string {
	if !m.color {
		return text
	}
	return ansiColor + text + ansiReset + ansiNeutral
}

func (m *tuiModel) white(line string) string {
	if !m.color {
		return line
	}
	return ansiNeutral + line + ansiReset
}

func safeTUIText(text string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\n':
			return r
		case '\t':
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(text))
}

func safeTUILine(text string) string {
	return strings.ReplaceAll(safeTUIText(text), "\n", " ")
}
