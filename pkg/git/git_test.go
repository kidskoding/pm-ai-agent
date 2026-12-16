package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadLog(t *testing.T) {
	commits, err := ReadLog(5)
	if err != nil {
		t.Fatalf("ReadLog: %v", err)
	}
	if len(commits) == 0 {
		t.Fatal("expected at least one commit")
	}
	c := commits[0]
	if c.Hash == "" {
		t.Error("expected non-empty hash")
	}
	if c.Author == "" {
		t.Error("expected non-empty author")
	}
	if c.Message == "" {
		t.Error("expected non-empty message")
	}
}

func TestLatestHash(t *testing.T) {
	hash, err := LatestHash()
	if err != nil {
		t.Fatalf("LatestHash: %v", err)
	}
	if len(hash) != 40 {
		t.Errorf("expected 40-char hash, got %d chars: %q", len(hash), hash)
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
	all, err := ReadLog(1)
	if err != nil || len(all) == 0 {
		t.Fatalf("ReadLog: %v", err)
	}
	newest := all[0].Time

	before, err := Since(newest.Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(before) == 0 || before[0].Hash != all[0].Hash {
		t.Fatalf("Since just before HEAD missed it: %+v", before)
	}

	after, err := Since(newest.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 0 {
		t.Fatalf("Since after HEAD returned %d commits", len(after))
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
