package git

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Commit struct {
	Hash    string
	Author  string
	Date    string
	Time    time.Time
	Message string
}

// ReadLog returns the last n commits from the current git repo.
func ReadLog(n int) ([]Commit, error) {
	return readLog(fmt.Sprintf("-n%d", n))
}

// Since returns the commits made after t, newest first.
func Since(t time.Time) ([]Commit, error) {
	return readLog("--since=" + t.Format(time.RFC3339))
}

// fieldSep can't appear in names or subjects, unlike "|".
const fieldSep = "\x1f"

func readLog(args ...string) ([]Commit, error) {
	args = append([]string{"log", "--format=%H" + fieldSep + "%an" + fieldSep + "%ct" + fieldSep + "%s"}, args...)
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return nil, gitError(err)
	}

	var commits []Commit
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		parts := strings.SplitN(line, fieldSep, 4)
		if len(parts) != 4 {
			continue
		}
		unix, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			continue
		}
		t := time.Unix(unix, 0)
		commits = append(commits, Commit{
			Hash:    parts[0],
			Author:  parts[1],
			Date:    t.Format(time.DateOnly),
			Time:    t,
			Message: parts[3],
		})
	}
	return commits, nil
}

// gitError keeps git's own explanation, which exec drops into Stderr.
func gitError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return fmt.Errorf("git: %s", strings.TrimSpace(string(exit.Stderr)))
	}
	return err
}

// LatestHash returns the SHA of HEAD.
func LatestHash() (string, error) {
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return "", gitError(err)
	}
	return strings.TrimSpace(string(out)), nil
}

type TodoItem struct {
	File string
	Line int
	Text string
}

var scannedExtensions = map[string]bool{
	".go": true, ".ts": true, ".js": true, ".py": true,
	".rs": true, ".java": true, ".cpp": true, ".c": true,
}

// ScanTodos walks root and returns all TODO/FIXME comments in source files.
func ScanTodos(root string) ([]TodoItem, error) {
	var items []TodoItem
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			name := info.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !scannedExtensions[filepath.Ext(path)] {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer func() { _ = f.Close() }()

		scanner := bufio.NewScanner(f)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			line := scanner.Text()
			upper := strings.ToUpper(line)
			if strings.Contains(upper, "TODO") || strings.Contains(upper, "FIXME") {
				rel, _ := filepath.Rel(root, path)
				items = append(items, TodoItem{
					File: rel,
					Line: lineNum,
					Text: strings.TrimSpace(line),
				})
			}
		}
		return nil
	})
	return items, err
}
