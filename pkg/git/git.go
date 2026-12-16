package git

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

// ReadLog returns the last n commits of the repository at root.
func ReadLog(root string, n int) ([]Commit, error) {
	return readLog(root, fmt.Sprintf("-n%d", n))
}

// Since returns the commits made after t, newest first.
func Since(root string, t time.Time) ([]Commit, error) {
	return readLog(root, "--since="+t.Format(time.RFC3339))
}

// fieldSep can't appear in names or subjects, unlike "|".
const fieldSep = "\x1f"

func readLog(root string, args ...string) ([]Commit, error) {
	args = append([]string{"-C", root, "log", "--format=%H" + fieldSep + "%an" + fieldSep + "%ct" + fieldSep + "%s"}, args...)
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
func LatestHash(root string) (string, error) {
	out, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", gitError(err)
	}
	return strings.TrimSpace(string(out)), nil
}

// IsAncestor reports whether commit a is an ancestor of commit b, which is
// how a new commit differs from a checkout or a reset.
func IsAncestor(root, a, b string) (bool, error) {
	_, err := exec.Command("git", "-C", root, "merge-base", "--is-ancestor", a, b).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	if err != nil {
		return false, gitError(err)
	}
	return true, nil
}

// Files lists the project's files relative to root. In a git repo it's
// what git tracks or would track, so ignored build output stays out;
// elsewhere it walks the tree, skipping hidden and dependency folders.
func Files(root string) ([]string, error) {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err == nil {
		var files []string
		for f := range strings.SplitSeq(string(out), "\x00") {
			if f != "" {
				files = append(files, filepath.FromSlash(f))
			}
		}
		return files, nil
	}

	var files []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || skippedDirs[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, rel)
		return nil
	})
	return files, err
}

var skippedDirs = map[string]bool{"node_modules": true, "vendor": true, "target": true, "dist": true, "build": true}

type TodoItem struct {
	File string
	Line int
	Text string
}

var scannedExtensions = map[string]bool{
	".c": true, ".cc": true, ".cpp": true, ".cs": true, ".go": true, ".h": true, ".hpp": true,
	".java": true, ".js": true, ".jsx": true, ".kt": true, ".nix": true, ".php": true, ".py": true,
	".rb": true, ".rs": true, ".scala": true, ".sh": true, ".swift": true, ".ts": true, ".tsx": true,
}

// Upper case only, so words like "todo list" in prose and names aren't markers.
var todoPattern = regexp.MustCompile(`\b(TODO|FIXME)\b`)

// ScanTodos returns the TODO and FIXME markers in root's source files.
func ScanTodos(root string) ([]TodoItem, error) {
	files, err := Files(root)
	if err != nil {
		return nil, err
	}

	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()

	var items []TodoItem
	for _, rel := range files {
		if !scannedExtensions[filepath.Ext(rel)] {
			continue
		}
		items = append(items, scanFile(r, rel)...)
	}
	return items, nil
}

// scanFile skips what it can't read, such as a file deleted since it was
// listed, a symlink out of the project or a minified line too long for the
// scanner.
func scanFile(r *os.Root, rel string) []TodoItem {
	f, err := r.Open(rel)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	var items []TodoItem
	scanner := bufio.NewScanner(f)
	for line := 1; scanner.Scan(); line++ {
		if text := scanner.Text(); todoPattern.MatchString(text) {
			items = append(items, TodoItem{File: rel, Line: line, Text: strings.TrimSpace(text)})
		}
	}
	return items
}
