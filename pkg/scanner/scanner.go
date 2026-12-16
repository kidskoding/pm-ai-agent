// Package scanner builds the file list the agent sees in its system prompt.
package scanner

import (
	"fmt"
	"strings"

	"github.com/kidskoding/pm-ai-agent/pkg/git"
)

// maxListed keeps a large repo's file list from filling the prompt; the
// agent can still read any file by path.
const maxListed = 300

// ProjectContext summarizes a project for the agent.
type ProjectContext struct {
	Structure string
	FileCount int
}

// ScanProject lists the files under root, one per line.
func ScanProject(root string) (*ProjectContext, error) {
	files, err := git.Files(root)
	if err != nil {
		return nil, err
	}

	var sb strings.Builder
	for i, f := range files {
		if i == maxListed {
			fmt.Fprintf(&sb, "...and %d more files\n", len(files)-maxListed)
			break
		}
		sb.WriteString(f + "\n")
	}
	return &ProjectContext{Structure: sb.String(), FileCount: len(files)}, nil
}
