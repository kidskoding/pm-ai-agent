package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/joho/godotenv"

	"github.com/kidskoding/pm-ai-agent/internal/agent"
	"github.com/kidskoding/pm-ai-agent/internal/daemon"
	"github.com/kidskoding/pm-ai-agent/internal/tui"
	"github.com/kidskoding/pm-ai-agent/internal/workflows"
	"github.com/kidskoding/pm-ai-agent/pkg/ghclient"
	"github.com/kidskoding/pm-ai-agent/pkg/scanner"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pm-ai-agent:", err)
		os.Exit(1)
	}
}

func run() error {
	_ = godotenv.Load()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// The agent can still read files by path when the listing fails, so a
	// failed scan only costs it the overview.
	files, fileCount := "(the file list isn't available)\n", 0
	if project, err := scanner.ScanProject("."); err == nil {
		files, fileCount = project.Structure, project.FileCount
	}

	github := ghclient.New()
	pmAgent, err := agent.New(ctx, files, github)
	if err != nil {
		return err
	}

	d := daemon.New(
		".",
		workflows.NewGroomingWorkflow(pmAgent, "."),
		workflows.NewStandupWorkflow(pmAgent, github, "."),
		workflows.NewStakeholderWorkflow(pmAgent, github, "."),
	)
	go d.Run(ctx)

	project := github.Repo()
	if project == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		project = filepath.Base(cwd)
	}

	ui := tui.New(tui.Config{
		Agent:      pmAgent,
		Root:       ".",
		Project:    project,
		ModelName:  pmAgent.Model(),
		GitHubRepo: github.Repo(),
		FileCount:  fileCount,
		Workflows: []tui.Workflow{
			{Name: "grooming", Title: "Backlog grooming", When: "After each commit", Output: "backlog/"},
			{Name: "standup", Title: "Daily standup", When: "Daily at " + d.StandupTime(), Output: "docs/standups/"},
			{Name: "stakeholder", Title: "Stakeholder update", When: "Mondays at 09:00", Output: "docs/updates/"},
		},
		Events: d.Events,
	})
	_, err = tea.NewProgram(ui, tea.WithAltScreen()).Run()
	return err
}
