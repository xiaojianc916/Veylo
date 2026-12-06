package conversation_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	"veylo/internal/features/conversation"
	convview "veylo/internal/features/conversation/view"
	"veylo/internal/workbench/slot"
)

// TestContributeOwnsItsRegions checks the conversation module, not the app,
// registers its sidebar section and side-chat pane, with their When conditions.
func TestContributeOwnsItsRegions(t *testing.T) {
	m := conversation.New(conversation.Deps{
		Sidebar:  func() *convview.Sidebar { return &convview.Sidebar{Projects: "p"} },
		SideChat: func() *convview.SideChat { return &convview.SideChat{Draft: new(string)} },
	})
	reg := slot.New()
	if err := reg.Declare(contract.SlotSidebarSection, slot.Spec{}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Declare(contract.SlotDockPanel, slot.Spec{}); err != nil {
		t.Fatal(err)
	}
	m.Contribute(reg)

	sidebar := reg.Contributions(contract.SlotSidebarSection, slot.ContextFrom("", "", map[string]string{"dock.surface": "true", "settings.open": "false"}))
	if len(sidebar) != 1 || sidebar[0].ID != "conversation.sidebar" || sidebar[0].When != "!settings.open" {
		t.Fatalf("sidebar = %+v", sidebar)
	}
	dock := reg.Contributions(contract.SlotDockPanel, slot.ContextFrom("", "", map[string]string{"dock.surface": "true", "settings.open": "false"}))
	if len(dock) != 1 || dock[0].ID != "conversation.dock.side-chat" || dock[0].Title == "" {
		t.Fatalf("dock = %+v", dock)
	}
	if dock[0].When != "dock.surface" {
		t.Fatalf("when = %q", dock[0].When)
	}
	// The renderer is the module's own view, not an app callback.
	if el := dock[0].Render(nil, slot.ContextFrom("", "", map[string]string{"dock.surface": "true", "settings.open": "false"})); el != (ui.Element{}) {
		t.Fatalf("render = %+v", el)
	}
}
