// Package backlog stores tasks as one JSON file each under a project's
// backlog/ directory, so they diff and merge like any other file.
package backlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

const dirName = "backlog"

// Load returns every task under root/backlog, oldest first since file
// names start with a creation timestamp. A missing directory is an empty
// backlog.
func Load(root string) ([]models.Task, error) {
	files, err := taskFiles(root)
	if err != nil {
		return nil, err
	}
	tasks := make([]models.Task, 0, len(files))
	for _, f := range files {
		tasks = append(tasks, f.task)
	}
	return tasks, nil
}

// Add writes task to a new file and returns its path relative to root.
func Add(root string, task models.Task) (string, error) {
	task.Title = strings.TrimSpace(task.Title)
	if task.Title == "" {
		return "", errors.New("task title is empty")
	}
	if !task.Priority.Valid() {
		return "", fmt.Errorf("priority %q is not LOW, MEDIUM or HIGH", task.Priority)
	}
	if task.Status == "" {
		task.Status = models.TaskPending
	}

	dir := filepath.Join(root, dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("task_%d.json", time.Now().UnixNano())
	if err := os.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	return filepath.Join(dirName, name), nil
}

// Delete removes the task whose title matches, ignoring case and
// surrounding space. It reports whether a task was removed.
func Delete(root, title string) (bool, error) {
	files, err := taskFiles(root)
	if err != nil {
		return false, err
	}
	title = strings.TrimSpace(title)
	for _, f := range files {
		if strings.EqualFold(strings.TrimSpace(f.task.Title), title) {
			return true, os.Remove(f.path)
		}
	}
	return false, nil
}

type taskFile struct {
	path string
	task models.Task
}

func taskFiles(root string) ([]taskFile, error) {
	dir := filepath.Join(root, dirName)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var files []taskFile
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var task models.Task
		if err := json.Unmarshal(data, &task); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		files = append(files, taskFile{path: path, task: task})
	}
	return files, nil
}
