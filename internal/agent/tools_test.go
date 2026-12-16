package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/genai"

	"github.com/kidskoding/pm-ai-agent/pkg/backlog"
)

func call(t *testing.T, tb toolbox, name, args string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(args), &m); err != nil {
		t.Fatal(err)
	}
	return tb.run(context.Background(), &genai.FunctionCall{Name: name, Args: m})
}

func TestCreateTaskMakesBacklogDir(t *testing.T) {
	tb := toolbox{root: t.TempDir()}

	out := call(t, tb, "create_task", `{"title":"Add login","user_story":"As a user I want to log in","priority":"high"}`)
	if !strings.HasPrefix(out, `Created task "Add login"`) {
		t.Fatalf("create_task: %s", out)
	}

	tasks, err := backlog.Load(tb.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].Title != "Add login" || tasks[0].Priority != "HIGH" || tasks[0].Status != "pending" {
		t.Fatalf("unexpected backlog: %+v", tasks)
	}
}

func TestCreateTaskRejectsBadPriority(t *testing.T) {
	tb := toolbox{root: t.TempDir()}
	out := call(t, tb, "create_task", `{"title":"x","user_story":"y","priority":"URGENT"}`)
	if !strings.HasPrefix(out, "Error:") {
		t.Fatalf("expected an error, got %s", out)
	}
}

func TestDeleteTaskMatchesWholeTitle(t *testing.T) {
	tb := toolbox{root: t.TempDir()}
	call(t, tb, "create_task", `{"title":"Add login page","user_story":"s","priority":"LOW"}`)
	call(t, tb, "create_task", `{"title":"Add login","user_story":"s","priority":"LOW"}`)

	if out := call(t, tb, "delete_task", `{"title":"add login"}`); out != `Deleted task "add login".` {
		t.Fatalf("delete_task: %s", out)
	}
	tasks, _ := backlog.Load(tb.root)
	if len(tasks) != 1 || tasks[0].Title != "Add login page" {
		t.Fatalf("deleted the wrong task, left %+v", tasks)
	}

	if out := call(t, tb, "delete_task", `{"title":"Add login"}`); out != `No task titled "Add login".` {
		t.Fatalf("second delete_task: %s", out)
	}
}

func TestReadFileStaysInProject(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "secret.txt"), []byte("hunter2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(parent, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	tb := toolbox{root: root}

	if out := call(t, tb, "read_file", `{"path":"main.go"}`); !strings.Contains(out, "package main") {
		t.Fatalf("read_file main.go: %s", out)
	}
	for _, p := range []string{"../secret.txt", filepath.Join(parent, "secret.txt"), "link.txt"} {
		out := call(t, tb, "read_file", `{"path":"`+p+`"}`)
		if strings.Contains(out, "hunter2") || !strings.HasPrefix(out, "Error:") {
			t.Errorf("read_file %s escaped the project: %s", p, out)
		}
	}
}

func TestReadFileTruncatesLargeFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Repeat("a", maxReadBytes+10)), 0o644); err != nil {
		t.Fatal(err)
	}
	out := call(t, toolbox{root: root}, "read_file", `{"path":"big.txt"}`)
	if !strings.Contains(out, "first 65536 bytes") || strings.Count(out, "a") > maxReadBytes+10 {
		t.Fatalf("expected a truncated read, got %d bytes", len(out))
	}
}

func TestGeneratePRD(t *testing.T) {
	tb := toolbox{root: t.TempDir()}

	if out := call(t, tb, "generate_prd", `{"filename":"auth","content":"# Auth"}`); out != "Wrote docs/prd/auth.md." {
		t.Fatalf("generate_prd: %s", out)
	}
	data, err := os.ReadFile(filepath.Join(tb.root, "docs", "prd", "auth.md"))
	if err != nil || string(data) != "# Auth" {
		t.Fatalf("PRD on disk: %q, %v", data, err)
	}

	for _, name := range []string{"../escape.md", "sub/dir.md", ""} {
		if out := call(t, tb, "generate_prd", `{"filename":"`+name+`","content":"x"}`); !strings.HasPrefix(out, "Error:") {
			t.Errorf("generate_prd accepted %q: %s", name, out)
		}
	}
}

func TestPostIssueWithoutGitHub(t *testing.T) {
	out := call(t, toolbox{root: t.TempDir()}, "post_github_issue", `{"title":"t","body":"b"}`)
	if !strings.Contains(out, "GITHUB_TOKEN") {
		t.Fatalf("expected a setup hint, got %s", out)
	}
}

func TestBadArgumentsAndUnknownTools(t *testing.T) {
	tb := toolbox{root: t.TempDir()}
	if out := call(t, tb, "create_task", `{"title":42}`); !strings.HasPrefix(out, "Error: invalid arguments for create_task") {
		t.Errorf("wrong argument type: %s", out)
	}
	if out := call(t, tb, "launch_rockets", `{}`); out != `Error: unknown tool "launch_rockets"` {
		t.Errorf("unknown tool: %s", out)
	}
}
