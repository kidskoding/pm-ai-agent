package workflows

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kidskoding/pm-ai-agent/pkg/git"
	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

type fakeRunner struct {
	prompts []string
	reply   string
}

func (f *fakeRunner) Run(_ context.Context, prompt string) (string, error) {
	f.prompts = append(f.prompts, prompt)
	return f.reply, nil
}

func headTime(t *testing.T) time.Time {
	t.Helper()
	commits, err := git.ReadLog(1)
	if err != nil || len(commits) == 0 {
		t.Fatalf("ReadLog: %v", err)
	}
	return commits[0].Time
}

func TestStandupWritesTheSummary(t *testing.T) {
	head := headTime(t)
	runner := &fakeRunner{reply: "## Standup"}
	w := NewStandupWorkflow(runner, nil, t.TempDir())
	w.Now = func() time.Time { return head.Add(time.Minute) }

	if err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(runner.prompts) != 1 || !strings.Contains(runner.prompts[0], "## Standup, "+head.Add(time.Minute).Format(time.DateOnly)) {
		t.Fatalf("prompts: %q", runner.prompts)
	}
	data, err := os.ReadFile(filepath.Join(w.Root, "docs", "standups", w.Now().Format(time.DateOnly)+".md"))
	if err != nil || string(data) != "## Standup" {
		t.Fatalf("standup file: %q, %v", data, err)
	}
}

func TestStandupSkipsQuietDays(t *testing.T) {
	runner := &fakeRunner{}
	w := NewStandupWorkflow(runner, nil, t.TempDir())
	w.Now = func() time.Time { return headTime(t).Add(48 * time.Hour) }

	if err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(runner.prompts) != 0 {
		t.Fatal("asked the model for a standup with no commits")
	}
	if _, err := os.Stat(filepath.Join(w.Root, "docs")); !os.IsNotExist(err) {
		t.Fatal("wrote a standup with no commits")
	}
}

func TestStakeholderWritesTheUpdate(t *testing.T) {
	runner := &fakeRunner{reply: "## Update"}
	w := NewStakeholderWorkflow(runner, nil, t.TempDir())
	w.Now = func() time.Time { return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC) }

	if err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(w.Root, "docs", "updates", "2026-12-14.md"))
	if err != nil || string(data) != "## Update" {
		t.Fatalf("update file: %q, %v", data, err)
	}
}

func TestStakeholderPromptSplitsTheBacklog(t *testing.T) {
	prompt := stakeholderPrompt("2026-12-14", nil, []models.Task{
		{Title: "Ship billing", Priority: models.High, Status: models.TaskCompleted},
		{Title: "Add SSO", Priority: models.Medium},
	})
	for _, want := range []string{"No commits landed this week.", "Completed tasks:\n- Ship billing", "Open tasks:\n- [MEDIUM] Add SSO", "## Update, 2026-12-14"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt is missing %q:\n%s", want, prompt)
		}
	}
}

func TestGroomingPromptCapsTodos(t *testing.T) {
	todos := make([]git.TodoItem, maxTodos+5)
	for i := range todos {
		todos[i] = git.TodoItem{File: "a.go", Line: i + 1, Text: "// TODO"}
	}
	prompt := groomingPrompt(todos, nil, []string{"Add login"})
	if strings.Count(prompt, "a.go:") != maxTodos || !strings.Contains(prompt, "...and 5 more") {
		t.Fatalf("TODO list wasn't capped:\n%s", prompt[:200])
	}
	if !strings.Contains(prompt, "- Add login") {
		t.Fatal("existing tasks are missing")
	}
}
