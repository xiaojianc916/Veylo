package shell_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"veylo/assets"
	"veylo/internal/contract"
	"veylo/internal/locales"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/route"
	"veylo/internal/workbench/shell"
	"veylo/internal/workbench/slot"
)

func TestShellRendersSlots(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	resolver := theme.NewResolver(reg)
	slots := slot.New()
	for _, id := range []contract.SlotID{
		contract.SlotSidebarSection, contract.SlotSidebarFooter,
		contract.SlotDockPanel, contract.SlotRoutePage,
	} {
		if err := slots.Declare(id, slot.Spec{}); err != nil {
			t.Fatalf("Declare %s: %v", id, err)
		}
	}
	if err := slots.Declare(contract.SlotStatusbarItem, slot.Spec{
		Groups: []string{contract.GroupLeading, contract.GroupTrailing},
	}); err != nil {
		t.Fatalf("Declare statusbar: %v", err)
	}
	mustAdd := func(c slot.Contribution) {
		t.Helper()
		if err := slots.Add(c); err != nil {
			t.Fatalf("Add %s: %v", c.ID, err)
		}
	}
	mustAdd(slot.Contribution{
		ID: "conv.list", Slot: contract.SlotSidebarSection,
		Render: func(c *ui.Context, sc slot.Context) ui.Element {
			return ui.Text(c, "Thread list")
		},
	})
	mustAdd(slot.Contribution{
		ID: "pref.footer", Slot: contract.SlotSidebarFooter,
		Render: func(c *ui.Context, sc slot.Context) ui.Element {
			return ui.Text(c, "Settings")
		},
	})
	mustAdd(slot.Contribution{
		ID: "conv.page.home", Slot: contract.SlotRoutePage, Key: "/",
		Render: func(c *ui.Context, sc slot.Context) ui.Element {
			return ui.Text(c, "Home page")
		},
	})
	mustAdd(slot.Contribution{
		ID: "ws.files", Slot: contract.SlotDockPanel, Title: "Files",
		Render: func(c *ui.Context, sc slot.Context) ui.Element {
			return ui.Text(c, "File tree")
		},
	})
	mustAdd(slot.Contribution{
		ID: "models.status", Slot: contract.SlotStatusbarItem, Group: "trailing",
		Render: func(c *ui.Context, sc slot.Context) ui.Element {
			return ui.Text(c, "gpt-4")
		},
	})

	state := &shell.State{SidebarOpen: true, DockOpen: true, Statusbar: true}
	s := &shell.Shell{
		Title:    "Veylo Test",
		State:    state,
		Router:   route.New("/"),
		Slots:    slots,
		Resolver: resolver,
		Inputs: func() theme.Inputs {
			return theme.Inputs{Mode: theme.ModeLight}
		},
		Context: func() slot.Context { return slot.Context{} },
	}
	tt := ui.NewTester(s.View, 1200, 800)
	for _, want := range []string{"Veylo Test", "Thread list", "Settings", "Home page", "Files", "gpt-4"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestShellShowsEmptyPageForUnknownRoute(t *testing.T) {
	reg, _ := theme.NewRegistry(assets.Themes())
	slots := slot.New()
	_ = slots.Declare(contract.SlotRoutePage, slot.Spec{})
	state := &shell.State{}
	s := &shell.Shell{
		Title: "T", State: state, Router: route.New("/nowhere"),
		Slots: slots, Resolver: theme.NewResolver(reg),
	}
	tt := ui.NewTester(s.View, 800, 600)
	if !tt.HasText("No page for this route") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

func TestShellDockOpensPanesFromTheLauncher(t *testing.T) {
	reg, _ := theme.NewRegistry(assets.Themes())
	slots := slot.New()
	_ = slots.Declare(contract.SlotDockPanel, slot.Spec{})
	for _, name := range []string{"Files", "Terminal"} {
		label := name
		_ = slots.Add(slot.Contribution{
			ID: "ws." + label, Slot: contract.SlotDockPanel, Title: label,
			Render: func(c *ui.Context, sc slot.Context) ui.Element {
				return ui.Text(c, "panel:"+label)
			},
		})
	}
	state := &shell.State{DockOpen: true}
	s := &shell.Shell{Title: "T", State: state, Router: route.New("/"), Slots: slots, Resolver: theme.NewResolver(reg)}
	tt := ui.NewTester(s.View, 1200, 800)

	// No pane is open: the launcher offers both, and no pane is drawn.
	if len(state.DockTabs) != 0 {
		t.Fatalf("dock opened with tabs: %v", state.DockTabs)
	}
	for _, want := range []string{"Files", "Terminal"} {
		if !tt.HasText(want) {
			t.Fatalf("launcher missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("panel:Files") {
		t.Fatalf("a pane rendered before one was opened: %q", tt.Texts())
	}

	// Choosing an offer opens it as the first tab.
	if err := tt.Click("Files"); err != nil {
		t.Fatalf("Click Files: %v", err)
	}
	tt.Frame()
	if len(state.DockTabs) != 1 || state.DockTabs[0] != "ws.Files" {
		t.Fatalf("dock tabs = %v", state.DockTabs)
	}
	if !tt.HasText("panel:Files") {
		t.Fatalf("chosen pane not shown: %q", tt.Texts())
	}

	// The add menu opens the second pane beside it.
	if err := tt.Click(locales.WbDockNewTab()); err != nil {
		t.Fatalf("Click add: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Terminal"); err != nil {
		t.Fatalf("Click Terminal in add menu: %v", err)
	}
	tt.Frame()
	if len(state.DockTabs) != 2 || !tt.HasText("panel:Terminal") {
		t.Fatalf("tabs = %v, texts %q", state.DockTabs, tt.Texts())
	}

	// Clicking the first tab switches back.
	if err := tt.Click("Files"); err != nil {
		t.Fatalf("Click Files tab: %v", err)
	}
	tt.Frame()
	if state.ActiveDockTab != 0 || !tt.HasText("panel:Files") {
		t.Fatalf("tab did not switch: index %d, texts %q", state.ActiveDockTab, tt.Texts())
	}
}
