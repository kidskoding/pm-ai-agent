package backlog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

func TestLoadWithoutBacklogDir(t *testing.T) {
	tasks, err := Load(t.TempDir())
	if err != nil || len(tasks) != 0 {
		t.Fatalf("got %v, %v", tasks, err)
	}
}

func TestLoadKeepsCreationOrder(t *testing.T) {
	root := t.TempDir()
	for _, title := range []string{"first", "second", "third"} {
		if _, err := Add(root, models.Task{Title: title, Priority: models.Low}); err != nil {
			t.Fatal(err)
		}
	}
	tasks, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 3 || tasks[0].Title != "first" || tasks[2].Title != "third" {
		t.Fatalf("got %+v", tasks)
	}
}

func TestLoadReportsBrokenFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "backlog")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "task_1.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("expected an error for a broken task file")
	}
}

func TestAddValidates(t *testing.T) {
	root := t.TempDir()
	if _, err := Add(root, models.Task{Title: "  ", Priority: models.Low}); err == nil {
		t.Error("accepted an empty title")
	}
	if _, err := Add(root, models.Task{Title: "x", Priority: "SOON"}); err == nil {
		t.Error("accepted an unknown priority")
	}
}

func TestBacklogStaysInsideRoot(t *testing.T) {
	outside := t.TempDir()
	if _, err := Add(outside, models.Task{Title: "not ours", Priority: models.Low}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(outside, "backlog"), filepath.Join(root, "backlog")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Error("Load followed a symlink out of the project")
	}
	if _, err := Add(root, models.Task{Title: "x", Priority: models.Low}); err == nil {
		t.Error("Add wrote through a symlink out of the project")
	}
	if _, err := Delete(root, "not ours"); err == nil {
		t.Error("Delete followed a symlink out of the project")
	}
}
