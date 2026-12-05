package shell_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"poietica/assets"
	"poietica/internal/contract"
	"poietica/internal/ui/theme"
	"poietica/internal/workbench/route"
	"poietica/internal/workbench/shell"
	"poietica/internal/workbench/slot"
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
		Title:    "Poietica Test",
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
	for _, want := range []string{"Poietica Test", "Thread list", "Settings", "Home page", "Files", "gpt-4"} {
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

func TestShellDockTabsSwitch(t *testing.T) {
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
	if !tt.HasText("panel:Files") {
		t.Fatalf("first panel not shown: %q", tt.Texts())
	}
	if err := tt.Click("Terminal"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if state.ActiveDockTab != 1 || !tt.HasText("panel:Terminal") {
		t.Fatalf("tab did not switch: index %d, texts %q", state.ActiveDockTab, tt.Texts())
	}
}
