package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/kidskoding/pm-ai-agent/pkg/backlog"
	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

type fakeAgent struct {
	reply   string
	err     error
	prompts []string
}

func (a *fakeAgent) GenerateResponse(_ context.Context, prompt string) (string, error) {
	a.prompts = append(a.prompts, prompt)
	return a.reply, a.err
}

func newModel(t *testing.T, agent Agent) Model {
	t.Helper()
	m := New(Config{
		Agent:     agent,
		Root:      t.TempDir(),
		Project:   "acme/shop",
		ModelName: "gemini-test",
		FileCount: 42,
		Workflows: []Workflow{
			{Name: "grooming", Title: "Backlog grooming", When: "After each commit", Output: "backlog/"},
			{Name: "standup", Title: "Daily standup", When: "Daily at 09:00", Output: "docs/standups/"},
		},
	})
	return update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
}

func update(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, _ := m.Update(msg)
	return next.(Model)
}

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	return update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func press(k tea.KeyType) tea.KeyMsg {
	return tea.KeyMsg{Type: k}
}

// run executes cmd and any batch it returns, feeding the messages that
// matter here back into the model.
func run(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			m = run(t, m, c)
		}
	case replyMsg, backlogMsg:
		next, next2 := m.Update(msg)
		m = run(t, next.(Model), next2)
	}
	return m
}

func TestSendAsksTheAgentAndShowsTheReply(t *testing.T) {
	agent := &fakeAgent{reply: "Added the task.\n"}
	m := newModel(t, agent)
	m = typeText(t, m, "  Add a task for CSV export  ")

	next, cmd := m.Update(press(tea.KeyEnter))
	m = next.(Model)
	if !m.waiting || m.input.Value() != "" {
		t.Fatalf("after enter: waiting=%v input=%q", m.waiting, m.input.Value())
	}
	if !strings.Contains(m.View(), "Thinking") {
		t.Error("view doesn't show that the agent is working")
	}

	m = run(t, m, cmd)
	if len(agent.prompts) != 1 || agent.prompts[0] != "Add a task for CSV export" {
		t.Fatalf("prompts = %q", agent.prompts)
	}
	if m.waiting {
		t.Error("still waiting after the reply")
	}
	want := []message{{userRole, "Add a task for CSV export"}, {agentRole, "Added the task."}}
	if len(m.messages) != len(want) || m.messages[0] != want[0] || m.messages[1] != want[1] {
		t.Errorf("messages = %+v", m.messages)
	}
}

func TestEnterIsIgnoredWhileWaitingOrEmpty(t *testing.T) {
	agent := &fakeAgent{}
	m := newModel(t, agent)

	m = typeText(t, m, "   ")
	if _, cmd := m.Update(press(tea.KeyEnter)); cmd != nil {
		t.Error("blank input was sent")
	}

	m.input.Reset()
	m.waiting = true
	m = typeText(t, m, "next question")
	m = update(t, m, press(tea.KeyEnter))
	if m.input.Value() != "next question" || len(m.messages) != 0 {
		t.Errorf("sent while waiting: input=%q messages=%v", m.input.Value(), m.messages)
	}
}

func TestAgentErrorShowsInChat(t *testing.T) {
	m := newModel(t, &fakeAgent{err: errors.New("quota exceeded")})
	m = typeText(t, m, "hi")
	next, cmd := m.Update(press(tea.KeyEnter))
	m = run(t, next.(Model), cmd)

	last := m.messages[len(m.messages)-1]
	if last.role != errorRole || last.text != "quota exceeded" {
		t.Errorf("last message = %+v", last)
	}
	if !strings.Contains(m.View(), "quota exceeded") {
		t.Error("error isn't on screen")
	}
}

func TestTypingOutsideChatDoesNotReachTheInput(t *testing.T) {
	m := newModel(t, &fakeAgent{})
	m = update(t, m, press(tea.KeyTab))
	if m.view != backlogView {
		t.Fatalf("view = %v after tab", m.view)
	}
	m = typeText(t, m, "jk")
	if m.input.Value() != "" {
		t.Errorf("input = %q", m.input.Value())
	}

	m = update(t, m, press(tea.KeyShiftTab))
	m = typeText(t, m, "jk")
	if m.view != chatView || m.input.Value() != "jk" {
		t.Errorf("view = %v, input = %q", m.view, m.input.Value())
	}
}

func TestTabCyclesThroughEveryView(t *testing.T) {
	m := newModel(t, &fakeAgent{})
	for _, want := range []view{backlogView, workflowsView, chatView} {
		m = update(t, m, press(tea.KeyTab))
		if m.view != want {
			t.Fatalf("view = %v, want %v", m.view, want)
		}
	}
}

func TestBacklogStates(t *testing.T) {
	m := newModel(t, &fakeAgent{})
	m.view = backlogView
	if !strings.Contains(m.View(), "Loading") {
		t.Error("no loading state before the backlog arrives")
	}

	m = update(t, m, backlogMsg{})
	if !strings.Contains(m.View(), "No tasks yet") {
		t.Error("no empty state")
	}

	m = update(t, m, backlogMsg{err: errors.New("backlog/task_1.json: unexpected end of JSON input")})
	if view := m.View(); !strings.Contains(view, "Couldn't read the backlog") || !strings.Contains(view, "task_1.json") {
		t.Errorf("error state missing:\n%s", view)
	}
}

func TestBacklogPutsUrgentPendingWorkFirstAndKeepsSelection(t *testing.T) {
	m := newModel(t, &fakeAgent{})
	m.view = backlogView
	tasks := []models.Task{
		{Title: "Tidy logs", Priority: models.Low},
		{Title: "Ship export", Priority: models.High, Status: models.TaskCompleted},
		{Title: "Fix login", Priority: models.High},
		{Title: "Add search", Priority: models.Medium},
	}
	m = update(t, m, backlogMsg{tasks: tasks})

	var order []string
	for _, task := range m.tasks {
		order = append(order, task.Title)
	}
	if got := strings.Join(order, ", "); got != "Fix login, Add search, Tidy logs, Ship export" {
		t.Errorf("order = %s", got)
	}

	m = typeText(t, m, "j")
	if m.tasks[m.selected].Title != "Add search" {
		t.Fatalf("selected %q", m.tasks[m.selected].Title)
	}
	m = update(t, m, backlogMsg{tasks: append([]models.Task{{Title: "New bug", Priority: models.High}}, tasks...)})
	if m.tasks[m.selected].Title != "Add search" {
		t.Errorf("selection moved to %q after reload", m.tasks[m.selected].Title)
	}

	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	if m.selected != len(m.tasks)-1 {
		t.Errorf("end selected %d", m.selected)
	}
	m = typeText(t, m, "j")
	if m.selected != len(m.tasks)-1 {
		t.Errorf("selection ran past the end: %d", m.selected)
	}
}

func TestBacklogReloadsFromDisk(t *testing.T) {
	m := newModel(t, &fakeAgent{})
	if _, err := backlog.Add(m.cfg.Root, models.Task{Title: "Write docs", UserStory: "As a user...", Priority: models.Low}); err != nil {
		t.Fatal(err)
	}
	m = run(t, m, m.loadBacklog())
	if len(m.tasks) != 1 || m.tasks[0].Title != "Write docs" {
		t.Errorf("tasks = %+v", m.tasks)
	}
}

func TestFinishedGroomingReloadsTheBacklog(t *testing.T) {
	m := newModel(t, &fakeAgent{})
	m = update(t, m, backlogMsg{})
	if err := os.MkdirAll(filepath.Join(m.cfg.Root, "backlog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := backlog.Add(m.cfg.Root, models.Task{Title: "From grooming", Priority: models.Medium}); err != nil {
		t.Fatal(err)
	}

	next, cmd := m.Update(workflowMsg{Name: "grooming", Status: models.WorkflowDone, LastRun: time.Now()})
	m = run(t, next.(Model), cmd)
	if len(m.tasks) != 1 {
		t.Errorf("backlog wasn't reloaded: %+v", m.tasks)
	}
}

func TestWorkflowStates(t *testing.T) {
	m := newModel(t, &fakeAgent{})
	m.view = workflowsView
	if !strings.Contains(m.View(), "Not run yet") {
		t.Error("idle workflows don't say so")
	}

	m = update(t, m, workflowMsg{Name: "standup", Status: models.WorkflowRunning, LastRun: time.Now()})
	if view := m.View(); !strings.Contains(view, "Running") || !strings.Contains(view, "Daily standup running") {
		t.Errorf("running state missing:\n%s", view)
	}

	m = update(t, m, workflowMsg{Name: "standup", Status: models.WorkflowFailed, LastRun: time.Now(), Err: "read git log: not a git repository"})
	if view := m.View(); !strings.Contains(view, "Daily standup failed") || !strings.Contains(view, "not a git repository") {
		t.Errorf("failure missing:\n%s", view)
	}
}

func TestViewFitsTheTerminal(t *testing.T) {
	long := strings.Repeat("a long line of agent output ", 40)
	for _, size := range [][2]int{{50, 12}, {80, 24}, {160, 48}} {
		m := newModel(t, &fakeAgent{})
		m = update(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = update(t, m, backlogMsg{tasks: []models.Task{{Title: long, UserStory: long, Priority: models.High}}})
		m = update(t, m, replyMsg{text: long})
		m = update(t, m, workflowMsg{Name: "standup", Status: models.WorkflowFailed, Err: long})

		for _, v := range []view{chatView, backlogView, workflowsView} {
			m.view = v
			lines := strings.Split(m.View(), "\n")
			if len(lines) != size[1] {
				t.Errorf("%dx%d view %v: %d lines", size[0], size[1], v, len(lines))
			}
			for i, line := range lines {
				if w := lipgloss.Width(line); w > size[0] {
					t.Errorf("%dx%d view %v line %d is %d wide", size[0], size[1], v, i, w)
				}
			}
		}
	}
}

func TestTinyTerminalAsksForMoreRoom(t *testing.T) {
	m := newModel(t, &fakeAgent{})
	m = update(t, m, tea.WindowSizeMsg{Width: 30, Height: 8})
	if !strings.Contains(m.View(), "Make the terminal at least") {
		t.Errorf("view = %q", m.View())
	}
}
