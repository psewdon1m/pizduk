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

const tuiAccent = "\x1b[38;2;110;215;225m"

func (m *tuiModel) View() tea.View {
	view := tea.NewView(m.viewContent())
	view.AltScreen = true
	return view
}

func (m *tuiModel) viewContent() string {
	if m.width < 20 || m.height < 9 {
		return ansi.Truncate("Enlarge the terminal", max(1, m.width-1), "")
	}
	title := "Pizduk  " + m.env.Version
	if m.test {
		title += "  ·  Test mode"
	}
	breadcrumb := "Command groups"
	if m.screen != tuiGroups {
		group := m.groups[m.groupIndex]
		breadcrumb = group.name
		if m.screen != tuiCommands {
			breadcrumb += " / " + strings.Join(group.commands[m.commandIndex].CLIPath[1:], " ")
		}
	}
	width := m.width - 2
	lines := []string{
		m.paint(tuiAccent, title), safeTUIText(breadcrumb), strings.Repeat("─", min(76, width)), "",
	}
	height := m.resultHeight()
	body, footer := m.viewBody(height)
	lines = append(lines, body...)
	for len(lines) < m.height-2 {
		lines = append(lines, "")
	}
	lines = append(lines, "", footer)
	for i, line := range lines {
		lines[i] = " " + ansi.Truncate(line, width, "…")
	}
	return strings.Join(lines, "\n")
}

func (m *tuiModel) viewBody(height int) ([]string, string) {
	switch m.screen {
	case tuiGroups:
		return m.menu(len(m.groups), m.groupIndex, height, func(i int) string {
			return m.groups[i].name
		}), "↑ / ↓ Move   Enter Open   Esc Exit"
	case tuiCommands:
		commands := m.groups[m.groupIndex].commands
		return m.menu(len(commands), m.commandIndex, height, func(i int) string {
			item := commands[i]
			risk, color := cliRiskLabel(item.Risk)
			return fmt.Sprintf("%-25s %s  %s", strings.Join(item.CLIPath[1:], " "),
				m.paint(color, fmt.Sprintf("%-4s", risk)), item.Title)
		}), "↑ / ↓ Move   Enter Select   Esc Back"
	case tuiInputs, tuiApproval:
		return m.viewForm(height)
	case tuiRunning:
		blocks := min(34, m.width-6)
		done := blocks * m.progress.Completed / max(1, m.progress.Total)
		elapsed := time.Since(m.started)
		spin := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		frame := int(elapsed/(120*time.Millisecond)) % len(spin)
		bar := m.paint(tuiAccent, strings.Repeat("━", done)) + strings.Repeat("─", blocks-done)
		return []string{bar, fmt.Sprintf("%c  %s", spin[frame], safeTUILine(m.progress.Stage)),
			"Elapsed " + elapsed.Truncate(time.Second).String()}, "Running command"
	case tuiResult:
		lines := m.resultLines()
		offset := m.resultOffset(lines)
		return lines[offset:min(len(lines), offset+height)], "↑ / ↓ Scroll   Esc Back"
	}
	return nil, ""
}

func (m *tuiModel) menu(count, selected, height int, label func(int) string) []string {
	start := max(0, min(selected-height/2, count-height))
	lines := make([]string, 0, height)
	for i := start; i < min(count, start+height); i++ {
		if i == selected {
			lines = append(lines, m.paint(tuiAccent, "›")+" "+label(i))
		} else {
			lines = append(lines, "  "+label(i))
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
		lines = append([]string{prompt}, m.menu(len(m.choices), m.choiceIndex, height-1, func(i int) string {
			return safeTUILine(m.choices[i])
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
	lines = append(lines, prompt, "› "+before+m.paint(tuiAccent, "▏")+after)
	if m.inputError != "" && len(lines) < height {
		lines = append(lines, m.paint(ansiBad, safeTUILine(m.inputError)))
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
	return ansiColor + text + ansiReset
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
