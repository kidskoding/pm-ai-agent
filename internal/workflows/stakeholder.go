package workflows

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kidskoding/pm-ai-agent/pkg/backlog"
	"github.com/kidskoding/pm-ai-agent/pkg/ghclient"
	"github.com/kidskoding/pm-ai-agent/pkg/git"
	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

// StakeholderWorkflow writes a plain-language weekly update from the last
// seven days of commits and the backlog, saves it under docs/updates/ and
// opens it as a GitHub issue.
type StakeholderWorkflow struct {
	Agent  Runner
	GitHub *ghclient.Client
	Root   string
	Now    func() time.Time
}

func NewStakeholderWorkflow(a Runner, gh *ghclient.Client, root string) *StakeholderWorkflow {
	return &StakeholderWorkflow{Agent: a, GitHub: gh, Root: root, Now: time.Now}
}

func (w *StakeholderWorkflow) Run(ctx context.Context) error {
	now := w.Now()
	commits, err := git.Since(w.Root, now.AddDate(0, 0, -7))
	if err != nil {
		return fmt.Errorf("read git log: %w", err)
	}
	tasks, err := backlog.Load(w.Root)
	if err != nil {
		return fmt.Errorf("load backlog: %w", err)
	}

	date := now.Format(time.DateOnly)
	update, err := w.Agent.Run(ctx, stakeholderPrompt(date, commits, tasks))
	if err != nil {
		return err
	}
	if err := writeDoc(w.Root, "updates", date, update); err != nil {
		return err
	}
	return w.GitHub.CreateIssue(ctx, "Stakeholder update, "+date, update, []string{"stakeholder-update"})
}

func stakeholderPrompt(date string, commits []git.Commit, tasks []models.Task) string {
	var sb strings.Builder
	sb.WriteString("Write this week's update for stakeholders who don't read code, such as a founder or an investor.\n\n")

	if len(commits) == 0 {
		sb.WriteString("No commits landed this week.\n\n")
	} else {
		sb.WriteString("Commits from the last seven days:\n")
		for _, c := range commits {
			fmt.Fprintf(&sb, "- %s: %s\n", c.Author, c.Message)
		}
		sb.WriteString("\n")
	}

	var pending, completed []models.Task
	for _, t := range tasks {
		if t.Status == models.TaskCompleted {
			completed = append(completed, t)
		} else {
			pending = append(pending, t)
		}
	}
	if len(completed) > 0 {
		sb.WriteString("Completed tasks:\n")
		for _, t := range completed {
			fmt.Fprintf(&sb, "- %s\n", t.Title)
		}
		sb.WriteString("\n")
	}
	if len(pending) > 0 {
		sb.WriteString("Open tasks:\n")
		for _, t := range pending {
			fmt.Fprintf(&sb, "- [%s] %s\n", t.Priority, t.Title)
		}
		sb.WriteString("\n")
	}

	fmt.Fprintf(&sb, "Format it as Markdown, starting with \"## Update, %s\", then three short paragraphs: **Shipped**, **In progress** and **At risk** (say \"Nothing flagged\" if nothing is). Use plain language with no jargon. Don't use any tools.", date)
	return sb.String()
}
