package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"pizduk/internal/adapters"
	"pizduk/internal/core"
)

type tuiScreen int

const (
	tuiGroups tuiScreen = iota
	tuiCommands
	tuiInputs
	tuiApproval
	tuiRunning
	tuiResult
)

type tuiGroup struct {
	name     string
	commands []core.Scenario
}

type tuiField struct {
	spec    core.InputSpec
	confirm string
}

type tuiTick uint64
type tuiProgress core.Progress
type tuiFinished core.Result

type tuiEditor struct {
	command *exec.Cmd
	done    chan error
}

type tuiModel struct {
	ctx      context.Context
	send     func(tea.Msg)
	registry *core.Registry
	env      core.Environment
	hostname string
	test     bool
	color    bool
	groups   []tuiGroup

	screen                   tuiScreen
	width, height            int
	groupIndex, commandIndex int
	fieldIndex, choiceIndex  int
	fields                   []tuiField
	choices                  []string
	value                    []rune
	cursor                   int
	inputError               string
	approvalPlan             []core.StepSpec
	request                  core.Request
	started                  time.Time
	run                      uint64
	progress                 core.Progress
	result                   string
	scroll                   int
}

func runTUI(registry *core.Registry, env core.Environment, test bool) int {
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) || os.Getenv("TERM") == "dumb" {
		fmt.Fprintln(os.Stderr, "Pizduk TUI requires an interactive terminal.")
		return core.ExitPrecheckFailed
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	model := newTUI(ctx, registry, env, test)
	model.hostname, _ = os.Hostname()
	model.color = terminalColorEnabled(os.Stdout)
	program := tea.NewProgram(model, tea.WithContext(ctx),
		tea.WithInput(os.Stdin), tea.WithOutput(os.Stdout))
	model.send = program.Send
	if _, err := program.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "Pizduk TUI:", err)
		return core.ExitGeneralFailure
	}
	return core.ExitSuccess
}

func newTUI(ctx context.Context, registry *core.Registry, env core.Environment, test bool) *tuiModel {
	grouped := make(map[string][]core.Scenario)
	for _, scenario := range registry.All() {
		if len(scenario.CLIPath) > 1 {
			name := scenario.CLIPath[0]
			grouped[name] = append(grouped[name], scenario)
		}
	}
	groups := make([]tuiGroup, 0, len(grouped))
	for name, commands := range grouped {
		sort.Slice(commands, func(i, j int) bool {
			return slices.Compare(commands[i].CLIPath, commands[j].CLIPath) < 0
		})
		groups = append(groups, tuiGroup{name, commands})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].name < groups[j].name })
	return &tuiModel{ctx: ctx, registry: registry, env: env, test: test, groups: groups, width: 80, height: 24}
}

func (m *tuiModel) Init() tea.Cmd { return nil }

func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		return m, m.key(msg)
	case tea.PasteMsg:
		if (m.screen == tuiInputs || m.screen == tuiApproval) && len(m.choices) == 0 {
			text := msg.Content
			if m.fields[m.fieldIndex].spec.Name == "public_key" {
				text = strings.TrimSpace(text)
				if strings.ContainsAny(text, "\r\n") || len(text)+len(string(m.value)) > 4096 {
					m.inputError = "Paste one OpenSSH public key (up to 4096 bytes)."
					break
				}
			}
			m.insertText(text)
		}
	case tuiProgress:
		if msg.Total > 0 {
			m.progress = core.Progress(msg)
		} else {
			m.progress.Stage = msg.Stage
		}
	case tuiTick:
		if m.screen == tuiRunning && uint64(msg) == m.run {
			return m, nextTUITick(m.run)
		}
	case tuiEditor:
		return m, tea.ExecProcess(msg.command, func(err error) tea.Msg {
			msg.done <- err
			return nil
		})
	case tuiFinished:
		return m, m.finish(core.Result(msg))
	}
	return m, nil
}

func (m *tuiModel) key(key tea.KeyPressMsg) tea.Cmd {
	if m.screen == tuiRunning {
		return nil
	}
	if key.String() == "ctrl+c" || (key.Code == tea.KeyEsc && m.screen == tuiGroups) {
		return tea.Quit
	}
	if key.Code == tea.KeyEsc {
		if m.screen == tuiCommands {
			m.screen = tuiGroups
		} else {
			m.clearCommand()
			m.screen = tuiCommands
		}
		return nil
	}
	if m.width < 20 || m.height < 9 {
		return nil
	}
	switch m.screen {
	case tuiGroups:
		if len(m.groups) != 0 && key.Code == tea.KeyEnter {
			m.commandIndex, m.screen = 0, tuiCommands
		} else {
			m.groupIndex = moveTUISelection(key.Code, m.groupIndex, len(m.groups))
		}
	case tuiCommands:
		commands := m.groups[m.groupIndex].commands
		if key.Code == tea.KeyEnter {
			return m.selectCommand(commands[m.commandIndex])
		}
		m.commandIndex = moveTUISelection(key.Code, m.commandIndex, len(commands))
	case tuiInputs, tuiApproval:
		return m.formKey(key)
	case tuiResult:
		switch key.Code {
		case tea.KeyUp:
			m.scroll--
		case tea.KeyDown:
			m.scroll++
		case tea.KeyPgUp:
			m.scroll -= m.resultHeight()
		case tea.KeyPgDown:
			m.scroll += m.resultHeight()
		}
		m.scroll = m.resultOffset(m.resultLines())
	}
	return nil
}

func moveTUISelection(key rune, current, length int) int {
	switch key {
	case tea.KeyUp:
		return max(0, current-1)
	case tea.KeyDown:
		return min(max(0, length-1), current+1)
	default:
		return current
	}
}

func (m *tuiModel) selectCommand(scenario core.Scenario) tea.Cmd {
	m.clearCommand()
	m.request = core.Request{Action: scenario.ID, RequestID: core.NewRequestID(),
		Test: m.test, Source: "tui", Inputs: make(map[string]interface{})}
	for _, input := range scenario.Inputs {
		if !input.Dynamic {
			m.fields = append(m.fields, tuiField{spec: input})
		}
	}
	if len(m.fields) == 0 {
		return m.execute()
	}
	m.screen = tuiInputs
	m.loadField()
	return nil
}

func (m *tuiModel) clearCommand() {
	clear(m.value)
	m.request = core.Request{}
	m.fields, m.choices, m.value, m.approvalPlan = nil, nil, nil, nil
	m.inputError, m.result = "", ""
	m.fieldIndex, m.scroll = 0, 0
}

func (m *tuiModel) loadField() {
	spec := m.fields[m.fieldIndex].spec
	m.value, m.cursor, m.inputError = nil, 0, ""
	m.choices = spec.Values
	if spec.Type == core.InputBoolean {
		m.choices = []string{"false", "true"}
	}
	m.choiceIndex = 0
	if spec.Default != nil {
		if index := slices.Index(m.choices, fmt.Sprint(spec.Default)); index >= 0 {
			m.choiceIndex = index
		}
	}
}

func (m *tuiModel) formKey(key tea.KeyPressMsg) tea.Cmd {
	if key.Code == tea.KeyEnter {
		return m.submitField()
	}
	if len(m.choices) != 0 {
		m.choiceIndex = moveTUISelection(key.Code, m.choiceIndex, len(m.choices))
		return nil
	}
	if m.screen == tuiApproval && len(m.approvalPlan) > 0 {
		m.scroll = moveTUISelection(key.Code, m.scroll, len(m.approvalPlan))
	}
	if key.String() == "ctrl+u" {
		clear(m.value)
		m.value, m.cursor = nil, 0
		return nil
	}
	switch key.Code {
	case tea.KeyLeft:
		m.cursor = max(0, m.cursor-1)
	case tea.KeyRight:
		m.cursor = min(len(m.value), m.cursor+1)
	case tea.KeyHome:
		m.cursor = 0
	case tea.KeyEnd:
		m.cursor = len(m.value)
	case tea.KeyBackspace:
		if m.cursor > 0 {
			m.value = slices.Delete(m.value, m.cursor-1, m.cursor)
			m.cursor--
		}
	case tea.KeyDelete:
		if m.cursor < len(m.value) {
			m.value = slices.Delete(m.value, m.cursor, m.cursor+1)
		}
	default:
		m.insertText(key.Text)
	}
	return nil
}

func (m *tuiModel) insertText(text string) {
	for _, r := range text {
		if !unicode.IsControl(r) && len(m.value) < 4096 {
			m.value = slices.Insert(m.value, m.cursor, r)
			m.cursor++
		}
	}
}

func (m *tuiModel) submitField() tea.Cmd {
	field := m.fields[m.fieldIndex]
	value := string(m.value)
	if field.spec.Type != core.InputSecret && !field.spec.Secret {
		value = strings.TrimSpace(value)
	}
	if len(m.choices) > 0 {
		value = m.choices[m.choiceIndex]
	}
	if m.screen == tuiApproval {
		match := value == field.confirm
		if field.spec.Name == "yes" {
			match = strings.EqualFold(value, field.confirm)
		}
		if !match {
			m.inputError = "Confirmation did not match."
			return nil
		}
		switch field.spec.Name {
		case "phrase":
			m.request.Approval.ConfirmationPhrase = value
		case "hostname":
			m.request.Approval.HostnameConfirmation = value
		}
	} else {
		scenario := core.Scenario{Inputs: []core.InputSpec{field.spec}}
		values, missing, err := core.ValidateInputs(scenario, map[string]interface{}{field.spec.Name: value})
		if err != nil {
			m.inputError = err.Error()
			return nil
		}
		if len(missing) > 0 {
			m.inputError = "A value is required."
			return nil
		}
		if normalized, ok := values[field.spec.Name]; ok {
			m.request.Inputs[field.spec.Name] = normalized
		}
	}
	clear(m.value)
	m.fieldIndex++
	if m.fieldIndex == len(m.fields) {
		return m.execute()
	}
	m.loadField()
	return nil
}

func (m *tuiModel) execute() tea.Cmd {
	m.screen = tuiRunning
	m.started, m.progress = time.Now(), core.Progress{Stage: "Prepare runtime", Total: 5}
	m.run++
	m.fields, m.choices, m.value = nil, nil, nil
	m.fieldIndex, m.cursor = 0, 0
	ctx, send, registry, env, request := m.ctx, m.send, m.registry, m.env, m.request
	return tea.Batch(nextTUITick(m.run), func() tea.Msg {
		ctx := core.WithProgress(ctx, func(p core.Progress) { send(tuiProgress(p)) })
		ctx = adapters.WithInteractiveRunner(ctx, func(command *exec.Cmd) error {
			done := make(chan error, 1)
			send(tuiEditor{command, done})
			select {
			case err := <-done:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		if err := waitForNameMigration(ctx, env); err != nil {
			return tuiFinished{Status: core.StatusFailed, Error: &core.ErrorInfo{Code: "MIGRATION_FAILED", Message: err.Error()}}
		}
		return tuiFinished(core.Execute(ctx, registry, env, request))
	})
}

func nextTUITick(run uint64) tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return tuiTick(run) })
}

func (m *tuiModel) finish(result core.Result) tea.Cmd {
	if result.Status == core.StatusInputRequired && len(result.Fields) != 0 {
		m.request.Approval = nil
		for _, field := range result.Fields {
			m.fields = append(m.fields, tuiField{spec: core.InputSpec{
				Name: field.Name, Type: field.Type, Prompt: field.Prompt, Required: field.Required,
				Values: field.Values, Default: field.Default, Minimum: field.Minimum, Maximum: field.Maximum,
			}})
		}
		m.screen = tuiInputs
		m.loadField()
		return nil
	}
	if result.Status == core.StatusApprovalRequired {
		m.request.Approval = &core.Approval{ApprovalID: result.ApprovalID, PlanHash: result.PlanHash}
		m.approvalPlan = result.Plan
		if result.Action == "system.exterminatus" {
			hostname, _ := os.Hostname()
			m.fields = []tuiField{
				{spec: core.InputSpec{Name: "phrase", Prompt: "Type EXTERMINATUS"}, confirm: "EXTERMINATUS"},
				{spec: core.InputSpec{Name: "hostname", Prompt: "Type the server hostname (" + hostname + ")"}, confirm: hostname},
			}
		} else {
			m.fields = []tuiField{{spec: core.InputSpec{Name: "yes", Prompt: "Type yes to continue"}, confirm: "yes"}}
		}
		m.screen = tuiApproval
		m.loadField()
		return nil
	}
	m.clearCommand()
	var body bytes.Buffer
	if result.Action == "meta.help" && result.Status == core.StatusSuccess {
		printHelp(&body, m.registry)
	} else {
		printResult(&body, result)
	}
	m.result = safeTUIText(strings.TrimRight(body.String(), "\n"))
	m.screen = tuiResult
	return nil
}
