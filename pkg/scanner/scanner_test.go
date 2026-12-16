package scanner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanProjectCapsTheList(t *testing.T) {
	dir := t.TempDir()
	for i := range maxListed + 2 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d.txt", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ctx, err := ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.FileCount != maxListed+2 {
		t.Errorf("FileCount = %d", ctx.FileCount)
	}
	if lines := strings.Count(ctx.Structure, "\n"); lines != maxListed+1 {
		t.Errorf("listed %d lines, want %d", lines, maxListed+1)
	}
	if !strings.HasSuffix(ctx.Structure, "...and 2 more files\n") {
		t.Errorf("missing the overflow line:\n%s", ctx.Structure[len(ctx.Structure)-60:])
	}
}
