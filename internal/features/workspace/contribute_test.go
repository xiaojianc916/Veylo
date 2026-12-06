package workspace_test

import (
	"testing"

	"veylo/internal/contract"
	"veylo/internal/features/workspace"
	wsview "veylo/internal/features/workspace/view"
	"veylo/internal/workbench/slot"
)

// TestContributeOwnsItsPanes checks the workspace module registers its dock
// panes itself.
func TestContributeOwnsItsPanes(t *testing.T) {
	m := workspace.New(workspace.Deps{Dock: func() *wsview.Model { return &wsview.Model{} }})
	reg := slot.New()
	if err := reg.Declare(contract.SlotDockPanel, slot.Spec{}); err != nil {
		t.Fatal(err)
	}
	m.Contribute(reg)
	panes := reg.Contributions(contract.SlotDockPanel, slot.ContextFrom("", "", map[string]string{"dock.surface": "true", "settings.open": "false"}))
	if len(panes) != 3 {
		t.Fatalf("panes = %+v", panes)
	}
	seen := map[string]bool{}
	for _, pane := range panes {
		seen[pane.ID] = true
		if pane.Title == "" || pane.When != "dock.surface" {
			t.Fatalf("pane = %+v", pane)
		}
	}
	for _, id := range []string{"workspace.dock.files", "workspace.dock.review", "workspace.dock.terminal"} {
		if !seen[id] {
			t.Errorf("missing %s", id)
		}
	}
}
