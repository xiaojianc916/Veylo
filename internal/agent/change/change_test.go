package change_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"poietica/internal/agent/change"
	"poietica/internal/agent/core"
	"poietica/internal/agent/store"
	"poietica/internal/agent/tool"
)

func tracker(t *testing.T) (*change.Tracker, string) {
	t.Helper()
	root := t.TempDir()
	mem := store.NewMemory()
	tr := change.New(change.Deps{Options: change.Options{
		Blobs:         mem.Blobs(),
		WorkspaceRoot: root,
		// The shadow repository lives outside the workspace, as it does in the
		// app's data directory, so a snapshot never contains itself.
		ShadowDir: filepath.Join(t.TempDir(), "shadow"),
	}})
	return tr, root
}

func exactPlan(paths ...string) tool.Plan {
	return tool.Plan{
		Effects:  tool.EffectWrite,
		Tracking: tool.Tracking{Level: tool.TrackingExact, Paths: paths},
	}
}

func env() tool.Env { return tool.Env{} }

func TestExactRestore(t *testing.T) {
	tr, root := tracker(t)
	ctx := context.Background()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	turn := core.NewTurnID()
	call := tool.Call{ID: core.NewCallID()}
	plan := exactPlan("a.txt")
	if err := tr.Before(ctx, core.NewSessionID(), turn, call, plan, env()); err != nil {
		t.Fatalf("Before: %v", err)
	}
	if err := os.WriteFile(path, []byte("after"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := tr.After(ctx, call, plan); err != nil {
		t.Fatalf("After: %v", err)
	}

	restore, err := tr.PlanRestore(ctx, turn)
	if err != nil {
		t.Fatalf("PlanRestore: %v", err)
	}
	if len(restore.Exact) != 1 || len(restore.Conflicts) != 0 {
		t.Fatalf("plan = %+v", restore)
	}
	if _, err := tr.Restore(ctx, turn, nil); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "before" {
		t.Fatalf("content = %q", got)
	}
}

func TestUserChangeIsAConflict(t *testing.T) {
	tr, root := tracker(t)
	ctx := context.Background()
	path := filepath.Join(root, "a.txt")
	_ = os.WriteFile(path, []byte("before"), 0o644)
	turn := core.NewTurnID()
	call := tool.Call{ID: core.NewCallID()}
	plan := exactPlan("a.txt")
	_ = tr.Before(ctx, core.NewSessionID(), turn, call, plan, env())
	_ = os.WriteFile(path, []byte("agent"), 0o644)
	_ = tr.After(ctx, call, plan)
	_ = os.WriteFile(path, []byte("user"), 0o644)

	restore, _ := tr.PlanRestore(ctx, turn)
	if len(restore.Conflicts) != 1 {
		t.Fatalf("conflicts = %+v", restore.Conflicts)
	}
	result, err := tr.Restore(ctx, turn, map[string]bool{"a.txt": true})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(result.Skipped) != 1 {
		t.Fatalf("skipped = %v", result.Skipped)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "user" {
		t.Fatalf("user change overwritten: %q", got)
	}
}

func TestRestoreRemovesNewFile(t *testing.T) {
	tr, root := tracker(t)
	ctx := context.Background()
	path := filepath.Join(root, "new.txt")
	turn := core.NewTurnID()
	call := tool.Call{ID: core.NewCallID()}
	plan := exactPlan("new.txt")
	_ = tr.Before(ctx, core.NewSessionID(), turn, call, plan, env())
	_ = os.WriteFile(path, []byte("created"), 0o644)
	_ = tr.After(ctx, call, plan)
	if _, err := tr.Restore(ctx, turn, nil); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("created file survived rollback")
	}
}

type readState struct{ modified bool }

func (r readState) MarkRead(string, string) {}
func (r readState) WasModified(string) bool { return r.modified }

func TestVerifyDetectsExternalChange(t *testing.T) {
	tr, _ := tracker(t)
	call := tool.Call{ID: core.NewCallID()}
	plan := exactPlan("a.txt")
	e := tool.Env{ReadStates: readState{modified: true}}
	if err := tr.Verify(context.Background(), call, plan, e); err == nil {
		t.Fatal("modified file passed verification")
	}
	e.ReadStates = readState{}
	if err := tr.Verify(context.Background(), call, plan, e); err != nil {
		t.Fatalf("unchanged file failed verification: %v", err)
	}
}

func TestIrreversibleEffectsAreReported(t *testing.T) {
	tr, _ := tracker(t)
	turn := core.NewTurnID()
	plan := tool.Plan{Effects: tool.EffectNetwork | tool.EffectExternal}
	_ = tr.Before(context.Background(), core.NewSessionID(), turn, tool.Call{ID: core.NewCallID()}, plan, env())
	restore, _ := tr.PlanRestore(context.Background(), turn)
	if len(restore.Irreversible) != 2 {
		t.Fatalf("irreversible = %v", restore.Irreversible)
	}
}

func TestSnapshotRestore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	tr, root := tracker(t)
	ctx := context.Background()
	path := filepath.Join(root, "b.txt")
	_ = os.WriteFile(path, []byte("original"), 0o644)
	turn := core.NewTurnID()
	plan := tool.Plan{Effects: tool.EffectExec, Tracking: tool.Tracking{Level: tool.TrackingSnapshot}}
	_ = tr.Before(ctx, core.NewSessionID(), turn, tool.Call{ID: core.NewCallID()}, plan, env())
	_ = os.WriteFile(path, []byte("changed by shell"), 0o644)
	restore, err := tr.PlanRestore(ctx, turn)
	if err != nil {
		t.Fatalf("PlanRestore: %v", err)
	}
	if restore.Snapshot == "" {
		t.Fatalf("no snapshot: %+v", restore)
	}
	if _, err := tr.Restore(ctx, turn, nil); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "original" {
		t.Fatalf("content = %q", got)
	}
}
