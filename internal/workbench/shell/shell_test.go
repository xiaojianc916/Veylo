package shell_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/uitest"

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
		Render: func(sc slot.Context) ui.Element {
			return ui.Text("Thread list")
		},
	})
	mustAdd(slot.Contribution{
		ID: "pref.footer", Slot: contract.SlotSidebarFooter,
		Render: func(sc slot.Context) ui.Element {
			return ui.Text("Settings")
		},
	})
	mustAdd(slot.Contribution{
		ID: "conv.page.home", Slot: contract.SlotRoutePage, Key: "/",
		Render: func(sc slot.Context) ui.Element {
			return ui.Text("Home page")
		},
	})
	mustAdd(slot.Contribution{
		ID: "ws.files", Slot: contract.SlotDockPanel, Title: "Files",
		Render: func(sc slot.Context) ui.Element {
			return ui.Text("File tree")
		},
	})
	mustAdd(slot.Contribution{
		ID: "models.status", Slot: contract.SlotStatusbarItem, Group: "trailing",
		Render: func(sc slot.Context) ui.Element {
			return ui.Text("gpt-4")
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
	tt := uitest.New(t, s.View, 1200, 800)
	for _, want := range []string{"Veylo Test", "Thread list", "Settings", "Home page", "Files", "gpt-4"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	// The footer actions sit at the sidebar's trailing edge, not under the
	// thread list's text.
	if r, ok := tt.Find("Settings"); !ok || r.X < shell.SidebarDefaultWidth/2 {
		t.Errorf("footer action at x = %v (found %v), want the trailing edge", r.X, ok)
	}
}

func TestSidebarDragsItsEdge(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	slots := slot.New()
	_ = slots.Declare(contract.SlotRoutePage, slot.Spec{})
	_ = slots.Add(slot.Contribution{
		ID: "home", Slot: contract.SlotRoutePage, Key: "/",
		Render: func(slot.Context) ui.Element { return ui.Text("Home") },
	})
	state := shell.NewState()
	state.SidebarOpen = true
	s := &shell.Shell{Title: "T", State: state, Router: route.New("/"), Slots: slots, Resolver: theme.NewResolver(reg)}
	tt := uitest.New(t, s.View, 1200, 800)

	// The grab area straddles the sidebar's edge: dragging it right widens the
	// sidebar, and the bounds stop it at either end.
	tt.Drag(ui.Point{X: shell.SidebarDefaultWidth, Y: 400}, ui.Point{X: 320, Y: 400})
	if got := state.SidebarWidth.Peek(); got != 320 {
		t.Fatalf("sidebar width = %v, want 320", got)
	}
	tt.Frame()
	tt.Drag(ui.Point{X: 320, Y: 400}, ui.Point{X: 900, Y: 400})
	if got := state.SidebarWidth.Peek(); got != shell.SidebarMaxWidth {
		t.Fatalf("sidebar width after overshoot = %v, want %v", got, shell.SidebarMaxWidth)
	}
}

func TestSidebarSplitterGripAppearsOnHover(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	slots := slot.New()
	_ = slots.Declare(contract.SlotRoutePage, slot.Spec{})
	_ = slots.Add(slot.Contribution{
		ID: "home", Slot: contract.SlotRoutePage, Key: "/",
		Render: func(slot.Context) ui.Element { return ui.Text("Home") },
	})
	state := shell.NewState()
	state.SidebarOpen = true
	s := &shell.Shell{Title: "T", State: state, Router: route.New("/"), Slots: slots, Resolver: theme.NewResolver(reg)}
	tt := uitest.New(t, s.View, 1200, 800)

	// The grip is painted below the middle of the band too: the fade runs the
	// whole height, not only its first half.
	x, y := int(shell.SidebarDefaultWidth), 600
	before := tt.Image().RGBAAt(x, y)
	tt.MoveTo(ui.Point{X: shell.SidebarDefaultWidth, Y: float32(y)})
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	after := tt.Image().RGBAAt(x, y)
	if after.R <= before.R+10 {
		t.Fatalf("grip pixel = %v on hover, was %v at rest", after, before)
	}
}

func TestDockDragsItsEdge(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	slots := slot.New()
	_ = slots.Declare(contract.SlotRoutePage, slot.Spec{})
	_ = slots.Add(slot.Contribution{
		ID: "home", Slot: contract.SlotRoutePage, Key: "/",
		Render: func(slot.Context) ui.Element { return ui.Text("Home") },
	})
	state := shell.NewState()
	state.SidebarOpen = true
	state.DockOpen = true
	s := &shell.Shell{Title: "T", State: state, Router: route.New("/"), Slots: slots, Resolver: theme.NewResolver(reg)}
	tt := uitest.New(t, s.View, 1200, 800)
	tt.Frame()

	// The dock's edge sits where the main card ends. Dragging it left widens
	// the dock by the same distance.
	seam := 1200 - shell.DockWidth - 2*shell.OuterGap
	tt.Drag(ui.Point{X: seam, Y: 400}, ui.Point{X: seam - 40, Y: 400})
	if got := state.DockWidth.Peek(); got != shell.DockWidth+40 {
		t.Fatalf("dock width = %v, want %v", got, shell.DockWidth+40)
	}
}

func TestSidebarClosingGlides(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	slots := slot.New()
	_ = slots.Declare(contract.SlotRoutePage, slot.Spec{})
	_ = slots.Add(slot.Contribution{
		ID: "home", Slot: contract.SlotRoutePage, Key: "/",
		Render: func(slot.Context) ui.Element { return ui.Text("Home") },
	})
	state := shell.NewState()
	state.SidebarOpen = true
	s := &shell.Shell{Title: "T", State: state, Router: route.New("/"), Slots: slots, Resolver: theme.NewResolver(reg)}
	tt := uitest.New(t, s.View, 1200, 800)
	tt.Frame()

	before, ok := tt.Find("Home")
	if !ok {
		t.Fatalf("home page missing in %q", tt.Texts())
	}
	state.SidebarOpen = false
	state.Refresh()
	// The main card takes its trailing gap at once, so read the glide after
	// that first frame, part-way along the curve.
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	mid, ok := tt.Find("Home")
	if !ok {
		t.Fatalf("home page missing in %q", tt.Texts())
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	after, ok := tt.Find("Home")
	if !ok {
		t.Fatalf("home page missing in %q", tt.Texts())
	}
	// The card follows the sidebar's width: it moves left over the curve
	// rather than arriving in one frame.
	if !(after.X < mid.X && mid.X < before.X) {
		t.Fatalf("home x = %v -> %v -> %v, want a glide to the left", before.X, mid.X, after.X)
	}
}

// TestSidebarSwapsWithTheContext guards the settings sidebar: the sections
// follow the shell's context on every Rev, so opening /settings replaces the
// thread list with the settings navigation.
func TestSidebarSwapsWithTheContext(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	slots := slot.New()
	_ = slots.Declare(contract.SlotSidebarSection, slot.Spec{})
	_ = slots.Declare(contract.SlotRoutePage, slot.Spec{})
	for _, c := range []slot.Contribution{
		{ID: "conv", Slot: contract.SlotSidebarSection, When: "!settings.open",
			Render: func(slot.Context) ui.Element { return ui.Text("Thread list") }},
		{ID: "pref", Slot: contract.SlotSidebarSection, When: "settings.open",
			Render: func(slot.Context) ui.Element { return ui.Text("Settings nav") }},
		{ID: "home", Slot: contract.SlotRoutePage, Key: "/",
			Render: func(slot.Context) ui.Element { return ui.Text("Home") }},
	} {
		if err := slots.Add(c); err != nil {
			t.Fatalf("Add %s: %v", c.ID, err)
		}
	}
	settings := false
	state := shell.NewState()
	state.SidebarOpen = true
	s := &shell.Shell{
		Title: "T", State: state, Router: route.New("/"), Slots: slots, Resolver: theme.NewResolver(reg),
		Context: func() slot.Context {
			open := "false"
			if settings {
				open = "true"
			}
			return slot.ContextFrom("", "", map[string]string{"settings.open": open})
		},
	}
	tt := uitest.New(t, s.View, 1200, 800)
	tt.Frame()
	if !tt.HasText("Thread list") || tt.HasText("Settings nav") {
		t.Fatalf("home sidebar = %q", tt.Texts())
	}

	settings = true
	state.Refresh()
	tt.Frame()
	if !tt.HasText("Settings nav") || tt.HasText("Thread list") {
		t.Fatalf("settings sidebar = %q", tt.Texts())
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
	tt := uitest.New(t, s.View, 800, 600)
	if !tt.HasText("No page for this route") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestShellFollowsStateChanges checks the retained regions: the sidebar, dock
// and status bar are made again when the app writes a field and bumps Rev, and
// the dock card stays up in full screen.
func TestShellFollowsStateChanges(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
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
	for _, c := range []slot.Contribution{
		{ID: "conv.list", Slot: contract.SlotSidebarSection, Render: func(slot.Context) ui.Element {
			return ui.Text("Thread list")
		}},
		{ID: "conv.page.home", Slot: contract.SlotRoutePage, Key: "/", Render: func(slot.Context) ui.Element {
			return ui.Text("Home page")
		}},
		{ID: "ws.files", Slot: contract.SlotDockPanel, Title: "Files", Render: func(slot.Context) ui.Element {
			return ui.Text("File tree")
		}},
		{ID: "models.status", Slot: contract.SlotStatusbarItem, Group: contract.GroupTrailing, Render: func(slot.Context) ui.Element {
			return ui.Text("gpt-4")
		}},
	} {
		if err := slots.Add(c); err != nil {
			t.Fatalf("Add %s: %v", c.ID, err)
		}
	}
	state := &shell.State{
		SidebarOpen: true, DockOpen: true, Statusbar: true,
		DockTabs: []string{"ws.files"}, ActiveDockTab: 0,
	}
	s := &shell.Shell{
		Title: "Veylo Test", State: state, Router: route.New("/"), Slots: slots,
		Resolver: theme.NewResolver(reg),
		Inputs:   func() theme.Inputs { return theme.Inputs{Mode: theme.ModeLight} },
	}
	tt := uitest.New(t, s.View, 1200, 800)
	fallbacks := theme.FallbackHits
	if !tt.HasText("Thread list") || !tt.HasText("File tree") || !tt.HasText("gpt-4") {
		t.Fatalf("regions missing at mount: %q", tt.Texts())
	}

	state.SidebarOpen = false
	state.Refresh()
	tt.Frame()
	if tt.HasText("Thread list") {
		t.Fatalf("sidebar stayed after hiding it: %q", tt.Texts())
	}

	state.DockFullscreen = true
	state.Refresh()
	tt.Frame()
	if !tt.HasText("File tree") {
		t.Fatalf("dock missing in full screen: %q", tt.Texts())
	}

	state.Statusbar = false
	state.Refresh()
	tt.Frame()
	if tt.HasText("gpt-4") {
		t.Fatalf("status bar stayed after hiding it: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if got := theme.FallbackHits; got != fallbacks {
		t.Fatalf("regions were made outside the theme scope (%d fallback hits)", got-fallbacks)
	}
}

// TestShellPageFollowsTheRoute checks that the page area follows the router
// without the view running again.
func TestShellPageFollowsTheRoute(t *testing.T) {
	reg, _ := theme.NewRegistry(assets.Themes())
	slots := slot.New()
	_ = slots.Declare(contract.SlotRoutePage, slot.Spec{})
	_ = slots.Add(slot.Contribution{
		ID: "conv.page.home", Slot: contract.SlotRoutePage, Key: "/",
		Render: func(slot.Context) ui.Element { return ui.Text("Home page") },
	})
	router := route.New("/")
	state := &shell.State{}
	s := &shell.Shell{Title: "T", State: state, Router: router, Slots: slots, Resolver: theme.NewResolver(reg)}
	tt := uitest.New(t, s.View, 800, 600)
	if !tt.HasText("Home page") {
		t.Fatalf("home page missing: %q", tt.Texts())
	}
	router.Push("/nowhere")
	tt.Frame()
	if !tt.HasText("No page for this route") {
		t.Fatalf("page did not follow the route: %q", tt.Texts())
	}
	router.Push("/")
	tt.Frame()
	if !tt.HasText("Home page") {
		t.Fatalf("page did not return home: %q", tt.Texts())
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
			Render: func(sc slot.Context) ui.Element {
				return ui.Text("panel:" + label)
			},
		})
	}
	state := &shell.State{DockOpen: true}
	s := &shell.Shell{Title: "T", State: state, Router: route.New("/"), Slots: slots, Resolver: theme.NewResolver(reg)}
	tt := uitest.New(t, s.View, 1200, 800)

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

	if err := tt.Click("Files"); err != nil {
		t.Fatalf("Click Files tab: %v", err)
	}
	tt.Frame()
	if state.ActiveDockTab != 0 || !tt.HasText("panel:Files") {
		t.Fatalf("tab did not switch: index %d, texts %q", state.ActiveDockTab, tt.Texts())
	}
}
