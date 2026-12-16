// Package workflows holds the jobs the daemon runs without being asked:
// backlog grooming, the daily standup and the weekly stakeholder update.
package workflows

import (
	"context"
	"os"
	"path/filepath"
)

// Runner answers one prompt in a fresh conversation, using tools as needed.
type Runner interface {
	Run(ctx context.Context, prompt string) (string, error)
}

func writeDoc(root, dir, date, content string) error {
	dir = filepath.Join(root, "docs", dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, date+".md"), []byte(content), 0o644)
}
