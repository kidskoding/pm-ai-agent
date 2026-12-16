// Package tui is the terminal interface: a chat with the agent, the backlog
// and the background workflows, one view at a time.
package tui

import (
	"context"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/kidskoding/pm-ai-agent/pkg/backlog"
	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

type Agent interface {
	GenerateResponse(ctx context.Context, prompt string) (string, error)
}

// Workflow describes one background job for the Workflows view.
type Workflow struct {
	Name   string
	Title  string
	When   string
	Output string
}

type Config struct {
	Agent      Agent
	Root       string
	Project    string
	ModelName  string
	GitHubRepo string
	FileCount  int
	Workflows  []Workflow
	Events     <-chan models.WorkflowRun
}

type view int

const (
	chatView view = iota
	backlogView
	workflowsView
	viewCount
)

type role int

const (
	userRole role = iota
	agentRole
	errorRole
)

type message struct {
	role role
	text string
}

var scrollKeys = key.NewBinding(key.WithKeys("pgup", "pgdown", "ctrl+u", "ctrl+d", "up", "down"))

type Model struct {
	cfg           Config
	width, height int
	view          view

	input    textinput.Model
	chat     viewport.Model
	spinner  spinner.Model
	messages []message
	waiting  bool

	tasks      []models.Task
	loaded     bool
	backlogErr error
	selected   int

	runs map[string]models.WorkflowRun
}

type replyMsg struct {
	text string
	err  error
}

type backlogMsg struct {
	tasks []models.Task
	err   error
}

type workflowMsg models.WorkflowRun

func New(cfg Config) Model {
	input := textinput.New()
	input.Prompt = "› "
	input.PromptStyle = accentStyle
	input.Placeholder = "Ask a question or give the agent a task"
	input.PlaceholderStyle = mutedStyle
	input.CharLimit = 4000
	input.Focus()

	chat := viewport.New(0, 0)
	chat.KeyMap = viewport.KeyMap{
		PageUp:       key.NewBinding(key.WithKeys("pgup")),
		PageDown:     key.NewBinding(key.WithKeys("pgdown")),
		HalfPageUp:   key.NewBinding(key.WithKeys("ctrl+u")),
		HalfPageDown: key.NewBinding(key.WithKeys("ctrl+d")),
		Up:           key.NewBinding(key.WithKeys("up")),
		Down:         key.NewBinding(key.WithKeys("down")),
		Left:         key.NewBinding(key.WithDisabled()),
		Right:        key.NewBinding(key.WithDisabled()),
	}

	return Model{
		cfg:     cfg,
		input:   input,
		chat:    chat,
		spinner: spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(mutedStyle)),
		runs:    map[string]models.WorkflowRun{},
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, m.loadBacklog(), m.listen())
}

func (m Model) ask(prompt string) tea.Cmd {
	return func() tea.Msg {
		text, err := m.cfg.Agent.GenerateResponse(context.Background(), prompt)
		return replyMsg{text: text, err: err}
	}
}

func (m Model) loadBacklog() tea.Cmd {
	return func() tea.Msg {
		tasks, err := backlog.Load(m.cfg.Root)
		return backlogMsg{tasks: tasks, err: err}
	}
}

func (m Model) listen() tea.Cmd {
	if m.cfg.Events == nil {
		return nil
	}
	return func() tea.Msg {
		run, ok := <-m.cfg.Events
		if !ok {
			return nil
		}
		return workflowMsg(run)
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case replyMsg:
		m.waiting = false
		if msg.err != nil {
			m.messages = append(m.messages, message{errorRole, msg.err.Error()})
		} else {
			m.messages = append(m.messages, message{agentRole, strings.TrimSpace(msg.text)})
		}
		m.syncChat()
		// The agent may have added tasks or written files along the way.
		return m, m.loadBacklog()

	case backlogMsg:
		m.setTasks(msg.tasks, msg.err)
		return m, nil

	case workflowMsg:
		run := models.WorkflowRun(msg)
		m.runs[run.Name] = run
		cmds := []tea.Cmd{m.listen()}
		switch run.Status {
		case models.WorkflowRunning:
			cmds = append(cmds, m.spinner.Tick)
		case models.WorkflowDone:
			cmds = append(cmds, m.loadBacklog())
		}
		return m, tea.Batch(cmds...)

	case spinner.TickMsg:
		if !m.busy() {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		if m.waiting {
			m.syncChat()
		}
		return m, cmd
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "tab":
		return m.switchView((m.view + 1) % viewCount)
	case "shift+tab":
		return m.switchView((m.view + viewCount - 1) % viewCount)
	}

	switch m.view {
	case chatView:
		return m.chatKey(msg)
	case backlogView:
		return m.backlogKey(msg)
	}
	return m, nil
}

func (m Model) switchView(v view) (tea.Model, tea.Cmd) {
	m.view = v
	if v == chatView {
		return m, m.input.Focus()
	}
	m.input.Blur()
	return m, nil
}

func (m Model) chatKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case msg.Type == tea.KeyEnter:
		prompt := strings.TrimSpace(m.input.Value())
		if prompt == "" || m.waiting {
			return m, nil
		}
		m.input.Reset()
		m.messages = append(m.messages, message{userRole, prompt})
		m.waiting = true
		m.syncChat()
		m.chat.GotoBottom()
		return m, tea.Batch(m.ask(prompt), m.spinner.Tick)
	case msg.Type == tea.KeyEsc:
		m.input.Reset()
		return m, nil
	case key.Matches(msg, scrollKeys):
		m.chat, cmd = m.chat.Update(msg)
		return m, cmd
	}
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) backlogKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		m.selected = max(m.selected-1, 0)
	case "down", "j":
		m.selected = min(m.selected+1, max(len(m.tasks)-1, 0))
	case "home", "g":
		m.selected = 0
	case "end", "G":
		m.selected = max(len(m.tasks)-1, 0)
	case "r":
		return m, m.loadBacklog()
	}
	return m, nil
}

// setTasks shows pending work first, most urgent at the top, and keeps the
// selection on the same task when the list reloads.
func (m *Model) setTasks(tasks []models.Task, err error) {
	m.loaded = true
	m.backlogErr = err
	if err != nil {
		return
	}
	var current string
	if m.selected < len(m.tasks) {
		current = m.tasks[m.selected].Title
	}
	slices.SortStableFunc(tasks, func(a, b models.Task) int {
		return taskRank(a) - taskRank(b)
	})
	m.tasks = tasks
	i := slices.IndexFunc(tasks, func(t models.Task) bool { return t.Title == current })
	if i < 0 {
		i = min(m.selected, len(tasks)-1)
	}
	m.selected = max(i, 0)
}

func taskRank(t models.Task) int {
	rank := 0
	switch t.Priority {
	case models.Medium:
		rank = 1
	case models.Low:
		rank = 2
	}
	if t.Status == models.TaskCompleted {
		rank += 3
	}
	return rank
}

func (m Model) busy() bool {
	if m.waiting {
		return true
	}
	for _, run := range m.runs {
		if run.Status == models.WorkflowRunning {
			return true
		}
	}
	return false
}

// layout sizes the chat to the space between the header and the input.
func (m *Model) layout() {
	inner := max(m.width-2*margin, 0)
	m.chat.Width = inner
	m.chat.Height = max(m.height-chatChrome, 0)
	m.input.Width = max(inner-len([]rune(m.input.Prompt))-1, 0)
	m.syncChat()
}

func (m *Model) syncChat() {
	atBottom := m.chat.AtBottom()
	m.chat.SetContent(m.chatContent())
	if atBottom {
		m.chat.GotoBottom()
	}
}
