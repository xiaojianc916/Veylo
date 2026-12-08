package change

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/store"
)

// TestSnapshotWorkspaceCost measures plan V7 on a 5,000-file workspace: the
// shadow snapshot's own cost, before the 1.5s degradation budget can hide it.
// It is opt-in (skipped with -short) because building the tree is the slow part.
func TestSnapshotWorkspaceCost(t *testing.T) {
	if testing.Short() {
		t.Skip("snapshot cost measurement builds a 5,000-file tree")
	}
	root := t.TempDir()
	const files = 5000
	for i := 0; i < files; i++ {
		dir := filepath.Join(root, fmt.Sprintf("d%02d", i/100))
		if i%100 == 0 {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(dir, fmt.Sprintf("f%04d.txt", i))
		if err := os.WriteFile(path, []byte("line one\nline two\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mem := store.NewMemory()
	tr := New(Deps{Options: Options{
		Blobs:           mem.Blobs(),
		WorkspaceRoot:   root,
		ShadowDir:       filepath.Join(t.TempDir(), "shadow"),
		MaxSnapshotTime: time.Hour, // measure the cost, do not degrade on it
	}})
	start := time.Now()
	rev, err := tr.snapshotWorkspace(context.Background(), core.NewTurnID())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("snapshotWorkspace: %v", err)
	}
	if rev == "" {
		t.Fatal("snapshot has no revision")
	}
	t.Logf("snapshot of %d files: %s", files, elapsed.Round(time.Millisecond))
}
