package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// commitAt makes an empty commit in dir dated t and returns its hash.
func commitAt(t *testing.T, dir, message string, when time.Time) string {
	t.Helper()
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Ada", "-c", "user.email=ada@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		date := when.Format(time.RFC3339)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		git("init", "-q")
	}
	git("commit", "-q", "--allow-empty", "-m", message)
	return git("rev-parse", "HEAD")
}

var day = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

func TestReadLog(t *testing.T) {
	dir := t.TempDir()
	commitAt(t, dir, "first | with a pipe", day)
	second := commitAt(t, dir, "second", day.Add(time.Hour))

	commits, err := ReadLog(dir, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 {
		t.Fatalf("got %d commits", len(commits))
	}
	c := commits[0]
	if c.Hash != second || c.Author != "Ada" || c.Message != "second" || !c.Time.Equal(day.Add(time.Hour)) || c.Date != c.Time.Format(time.DateOnly) {
		t.Fatalf("newest commit: %+v", c)
	}
	if commits[1].Message != "first | with a pipe" {
		t.Fatalf("message: %q", commits[1].Message)
	}
}

func TestReadLogOutsideARepo(t *testing.T) {
	_, err := ReadLog(t.TempDir(), 1)
	if err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("got %v", err)
	}
}

func TestLatestHashAndIsAncestor(t *testing.T) {
	dir := t.TempDir()
	first := commitAt(t, dir, "first", day)
	second := commitAt(t, dir, "second", day.Add(time.Hour))

	head, err := LatestHash(dir)
	if err != nil || head != second {
		t.Fatalf("LatestHash = %q, %v", head, err)
	}
	if ok, err := IsAncestor(dir, first, second); err != nil || !ok {
		t.Fatalf("first should be an ancestor of second: %v, %v", ok, err)
	}
	if ok, err := IsAncestor(dir, second, first); err != nil || ok {
		t.Fatalf("second isn't an ancestor of first: %v, %v", ok, err)
	}
	if _, err := IsAncestor(dir, first, "nope"); err == nil {
		t.Fatal("expected an error for an unknown commit")
	}
}

func TestScanTodos(t *testing.T) {
	dir := t.TempDir()
	content := `package foo

// TODO: fix this later
func bar() {
	// FIXME: this is broken
	x := 1
	_ = x
}
`
	if err := os.WriteFile(filepath.Join(dir, "foo.go"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	items, err := ScanTodos(dir)
	if err != nil {
		t.Fatalf("ScanTodos: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d: %+v", len(items), items)
	}
	if items[0].Line != 3 {
		t.Errorf("expected line 3, got %d", items[0].Line)
	}
	if items[1].Line != 5 {
		t.Errorf("expected line 5, got %d", items[1].Line)
	}
}

func TestScanTodos_IgnoresGitDir(t *testing.T) {
	dir := t.TempDir()
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0755); err != nil {
		t.Fatal(err)
	}
	content := "// TODO: should be ignored\n"
	if err := os.WriteFile(filepath.Join(gitDir, "config"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	items, err := ScanTodos(dir)
	if err != nil {
		t.Fatalf("ScanTodos: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("expected 0 items from .git dir, got %d", len(items))
	}
}

func TestSince(t *testing.T) {
	dir := t.TempDir()
	commitAt(t, dir, "old", day)
	recent := commitAt(t, dir, "recent", day.Add(48*time.Hour))

	commits, err := Since(dir, day.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 1 || commits[0].Hash != recent {
		t.Fatalf("Since = %+v", commits)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFilesRespectsGitignore(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	write(t, filepath.Join(dir, ".gitignore"), "dist/\n")
	write(t, filepath.Join(dir, "main.go"), "package main\n")
	write(t, filepath.Join(dir, "dist", "bundle.js"), "// TODO: generated\n")

	files, err := Files(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(files, ",") != ".gitignore,main.go" {
		t.Fatalf("Files = %v", files)
	}
}

func TestFilesOutsideGitSkipsDependencies(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "app.py"), "")
	write(t, filepath.Join(dir, "node_modules", "lib", "index.js"), "")
	write(t, filepath.Join(dir, ".cache", "x"), "")

	files, err := Files(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "app.py" {
		t.Fatalf("Files = %v", files)
	}
}

func TestScanTodosMatchesMarkersOnly(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "todo.go"), "package todo\n\nvar todos []string // TODOS aren't markers\n// TODO(ani): real one\n")

	items, err := ScanTodos(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Line != 4 {
		t.Fatalf("ScanTodos = %+v", items)
	}
}

func TestScanTodosSkipsSymlinksOutOfRoot(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.go")
	write(t, outside, "// TODO: not this project's\n")
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "leak.go")); err != nil {
		t.Fatal(err)
	}

	items, err := ScanTodos(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("ScanTodos read through a symlink: %+v", items)
	}
}
