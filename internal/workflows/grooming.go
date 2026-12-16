package workflows

import (
	"context"
	"fmt"
	"strings"

	"github.com/kidskoding/pm-ai-agent/pkg/backlog"
	"github.com/kidskoding/pm-ai-agent/pkg/git"
)

// maxTodos keeps a codebase full of TODOs from crowding out the rest of the prompt.
const maxTodos = 100

// GroomingWorkflow turns new TODOs and recent commits into backlog tasks.
type GroomingWorkflow struct {
	Agent Runner
	Root  string
}

func NewGroomingWorkflow(a Runner, root string) *GroomingWorkflow {
	return &GroomingWorkflow{Agent: a, Root: root}
}

func (w *GroomingWorkflow) Run(ctx context.Context) error {
	todos, err := git.ScanTodos(w.Root)
	if err != nil {
		return fmt.Errorf("scan todos: %w", err)
	}
	commits, err := git.ReadLog(w.Root, 10)
	if err != nil {
		return fmt.Errorf("read git log: %w", err)
	}
	existing, err := backlog.Load(w.Root)
	if err != nil {
		return fmt.Errorf("load backlog: %w", err)
	}
	titles := make([]string, len(existing))
	for i, t := range existing {
		titles[i] = t.Title
	}

	_, err = w.Agent.Run(ctx, groomingPrompt(todos, commits, titles))
	return err
}

func groomingPrompt(todos []git.TodoItem, commits []git.Commit, existing []string) string {
	var sb strings.Builder
	sb.WriteString("Groom the backlog after the latest commit.\n\n")

	if len(todos) > 0 {
		sb.WriteString("TODO and FIXME comments in the code:\n")
		for i, t := range todos {
			if i == maxTodos {
				fmt.Fprintf(&sb, "...and %d more\n", len(todos)-maxTodos)
				break
			}
			fmt.Fprintf(&sb, "- %s:%d: %s\n", t.File, t.Line, t.Text)
		}
		sb.WriteString("\n")
	}

	if len(commits) > 0 {
		sb.WriteString("Recent commits:\n")
		for _, c := range commits {
			fmt.Fprintf(&sb, "- %s %s (%s): %s\n", c.Hash[:7], c.Author, c.Date, c.Message)
		}
		sb.WriteString("\n")
	}

	if len(existing) > 0 {
		sb.WriteString("Already in the backlog, so don't add these again:\n")
		for _, t := range existing {
			fmt.Fprintf(&sb, "- %s\n", t)
		}
		sb.WriteString("\n")
	}

	sb.WriteString("Use create_task for missing functionality or technical debt that matters to the product. Be selective. If nothing important is missing, create nothing.")
	return sb.String()
}
