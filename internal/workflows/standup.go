package workflows

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kidskoding/pm-ai-agent/pkg/ghclient"
	"github.com/kidskoding/pm-ai-agent/pkg/git"
)

// StandupWorkflow summarizes the last day of commits per person, saves it
// under docs/standups/ and adds it to the standup-log issue on GitHub.
type StandupWorkflow struct {
	Agent  Runner
	GitHub *ghclient.Client
	Root   string
	Now    func() time.Time
}

func NewStandupWorkflow(a Runner, gh *ghclient.Client, root string) *StandupWorkflow {
	return &StandupWorkflow{Agent: a, GitHub: gh, Root: root, Now: time.Now}
}

func (w *StandupWorkflow) Run(ctx context.Context) error {
	now := w.Now()
	commits, err := git.Since(w.Root, now.Add(-24*time.Hour))
	if err != nil {
		return fmt.Errorf("read git log: %w", err)
	}
	// With no commits there's nothing to summarize, and an empty standup
	// would only add noise to the log issue.
	if len(commits) == 0 {
		return nil
	}

	date := now.Format(time.DateOnly)
	summary, err := w.Agent.Run(ctx, standupPrompt(date, commits))
	if err != nil {
		return err
	}
	if err := writeDoc(w.Root, "standups", date, summary); err != nil {
		return err
	}
	return w.GitHub.CommentOnLabeledIssue(ctx, "standup-log", "Daily Standup Log", summary)
}

func standupPrompt(date string, commits []git.Commit) string {
	var sb strings.Builder
	sb.WriteString("Write the daily standup for the engineering team from the last 24 hours of commits.\n\n")
	for _, c := range commits {
		fmt.Fprintf(&sb, "- %s, %s: %s\n", c.Author, c.Time.Format("Mon 15:04"), c.Message)
	}
	fmt.Fprintf(&sb, "\nFormat it as Markdown, starting with \"## Standup, %s\". Give each person who committed one line: **Name**: what they worked on in a sentence or two, and any blocker the commit messages point to. Keep it short and factual. Don't use any tools.", date)
	return sb.String()
}
