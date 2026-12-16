// Package workflows holds the jobs the daemon runs without being asked:
// backlog grooming, the daily standup and the weekly stakeholder update.
package workflows

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Runner answers one prompt in a fresh conversation, using tools as needed.
type Runner interface {
	Run(ctx context.Context, prompt string) (string, error)
}

// writeDoc saves a report as docs/<dir>/<date>.md. It refuses an empty
// report, which would otherwise be written and posted to GitHub as is.
func writeDoc(root, dir, date, content string) error {
	if strings.TrimSpace(content) == "" {
		return errors.New("the model returned an empty report")
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	dir = filepath.Join("docs", dir)
	if err := r.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return r.WriteFile(filepath.Join(dir, date+".md"), []byte(content), 0o644)
}
