package view_test

import (
	"testing"

	"veylo/internal/contract"
	"veylo/internal/plugin/host"
	"veylo/internal/plugin/view"
	"veylo/internal/workbench/slot"
	sdk "veylo/sdk/api"
)

// TestContributeRegistersAndReconcilesPanels checks the plugin view owns the
// dock contributions: a panel becomes one, and a removed plugin's pane goes.
func TestContributeRegistersAndReconcilesPanels(t *testing.T) {
	reg := slot.New()
	if err := reg.Declare(contract.SlotDockPanel, slot.Spec{}); err != nil {
		t.Fatal(err)
	}
	model := view.New(view.Options{})
	panels := []host.Panel{
		{PluginID: "acme.github", ID: "acme.github.prs", Slot: sdk.SlotDockPanel, Title: "Pull requests"},
		{PluginID: "acme.github", ID: "acme.github.status", Slot: sdk.SlotSidebarSection, Title: "Status"},
	}
	view.Contribute(reg, panels, model)
	got := reg.Contributions(contract.SlotDockPanel, slot.Context{})
	if len(got) != 1 {
		t.Fatalf("contributions = %+v", got)
	}
	if got[0].ID != "plugin.acme.github.prs" || got[0].Source != slot.Plugin || got[0].Title != "Pull requests" {
		t.Fatalf("contribution = %+v", got[0])
	}
	// A plugin whose panes are gone is removed, including its old source.
	view.Contribute(reg, nil, model)
	if left := reg.Contributions(contract.SlotDockPanel, slot.Context{}); len(left) != 0 {
		t.Fatalf("stale contributions = %+v", left)
	}
}
