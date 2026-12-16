// Package backlog stores tasks as one JSON file each under a project's
// backlog/ directory, so they diff and merge like any other file.
package backlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

const dirName = "backlog"

// Load returns every task under root/backlog, oldest first since file
// names start with a creation timestamp. A missing directory is an empty
// backlog.
func Load(root string) ([]models.Task, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	files, err := taskFiles(r)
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

	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return "", err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	if err := r.MkdirAll(dirName, 0o755); err != nil {
		return "", err
	}
	file := filepath.Join(dirName, fmt.Sprintf("task_%d.json", time.Now().UnixNano()))
	if err := r.WriteFile(file, append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	return file, nil
}

// Delete removes the task whose title matches, ignoring case and
// surrounding space. It reports whether a task was removed.
func Delete(root, title string) (bool, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return false, err
	}
	defer func() { _ = r.Close() }()
	files, err := taskFiles(r)
	if err != nil {
		return false, err
	}
	title = strings.TrimSpace(title)
	for _, f := range files {
		if strings.EqualFold(strings.TrimSpace(f.task.Title), title) {
			return true, r.Remove(f.path)
		}
	}
	return false, nil
}

type taskFile struct {
	path string
	task models.Task
}

// taskFiles reads through r, so a backlog/ that is a symlink out of the
// project is an error instead of someone else's files.
func taskFiles(r *os.Root) ([]taskFile, error) {
	dir, err := r.Open(dirName)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := dir.ReadDir(-1)
	_ = dir.Close()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })

	var files []taskFile
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dirName, e.Name())
		data, err := r.ReadFile(path)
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
