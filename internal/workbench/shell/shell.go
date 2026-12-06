// Package shell is the window's outer layout: chrome, sidebar, main content
// card, dock and status bar.
//
// It knows nothing about conversations, models or files. Every region that can
// be extended is a slot, and everything visible in the regions comes from a
// contribution, so the shell never imports a feature.
package shell

import (
	"context"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	icommand "github.com/egoist/mygo/ui/command"
	"veylo/internal/locales"

	"veylo/internal/contract"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/command"
	"veylo/internal/workbench/dispatch"
	"veylo/internal/workbench/route"
	"veylo/internal/workbench/slot"
)

// State is the shell state the app owns. It lives on the UI thread.
type State struct {
	SidebarOpen    bool
	DockOpen       bool
	DockFullscreen bool
	// DockWidth is the resizable dock width.
	DockWidth float32
	// DockTabs are the panes the user opened, by contribution ID, in tab
	// order. An empty list shows the launcher.
	DockTabs []string
	// ActiveDockTab is the selected index in DockTabs; -1 means no pane is
	// open and the launcher shows.
	ActiveDockTab int
	// Statusbar shows the bottom strip when true.
	Statusbar bool
}

// OpenDockTab opens a pane in the dock, or focuses it when it is already open.
func (s *State) OpenDockTab(id string) {
	for i, tab := range s.DockTabs {
		if tab == id {
			s.ActiveDockTab = i
			return
		}
	}
	s.DockTabs = append(s.DockTabs, id)
	s.ActiveDockTab = len(s.DockTabs) - 1
}

// closeDockTab removes a pane and keeps its neighbour selected.
func (s *State) closeDockTab(id string) {
	for i, tab := range s.DockTabs {
		if tab != id {
			continue
		}
		s.DockTabs = append(s.DockTabs[:i:i], s.DockTabs[i+1:]...)
		if s.ActiveDockTab > i || s.ActiveDockTab == len(s.DockTabs) {
			s.ActiveDockTab--
		}
		return
	}
}

// Shell builds the window.
type Shell struct {
	Title    string
	State    *State
	Router   *route.Router
	Slots    *slot.Registry
	Resolver *theme.Resolver
	Commands *command.Registry
	Dispatch *dispatch.Dispatcher
	// Inputs returns the current theme inputs. It runs once per frame.
	Inputs func() theme.Inputs
	// InputsFor is Inputs when the caller needs the frame's context (the
	// system's dark mode, the desktop preferences). It wins over Inputs.
	InputsFor func(c *ui.Context) theme.Inputs
	// Context returns the values slot expressions read.
	Context func() slot.Context
	// ChromeStart builds the controls at the left of the title bar; nil leaves
	// the title centered between two equal spacers.
	ChromeStart func(c *ui.Context)
	// ChromeEnd builds the window controls at the right of the title bar.
	ChromeEnd func(c *ui.Context)
	// OnDockTabOpen runs when the user opens a pane from the dock's launcher
	// or add menu, so the app can load that pane's data.
	OnDockTabOpen func(id string)
	// Overlays builds dialogs, popovers and toasts after the shell.
	Overlays func(c *ui.Context)
	// Palette is the command palette state. Nil disables the palette.
	Palette *icommand.State

	footerMore bool
	dockAdd    bool
}

// View builds the window at the current route.
func (s *Shell) View(c *ui.Context) {
	if s.Slots == nil || s.Resolver == nil || s.State == nil || s.Router == nil {
		return
	}
	s.Router.Sync()
	res := s.Resolver.BeginResolved(c, s.currentInputs(c))
	defer theme.Exit()
	t := res.Tokens

	root := ui.Column(c).Fill().Background(t.Color.Bg.Sunken)
	root.Children(func() {
		s.chrome(c)
		body := ui.Row(c).Grow(1).AlignItems(ui.Stretch)
		body.Children(func() {
			if s.State.SidebarOpen {
				s.sidebar(c)
			}
			s.content(c)
		})
		if s.State.Statusbar {
			s.statusbar(c)
		}
		if s.Overlays != nil {
			s.Overlays(c)
		}
		if s.Palette != nil && s.Commands != nil && s.Palette.Open {
			if cmd, chosen := command.Palette(c, s.Commands, s.currentContext(), s.Palette); chosen {
				if cmd.Run != nil {
					_ = cmd.Run(context.Background(), command.Args{})
				}
			}
		}
	})
}

func (s *Shell) currentInputs(c *ui.Context) theme.Inputs {
	var in theme.Inputs
	switch {
	case s.InputsFor != nil:
		in = s.InputsFor(c)
	case s.Inputs != nil:
		in = s.Inputs()
	}
	in.RegistryRev = s.Resolver.Registry().Revision()
	return in
}

func (s *Shell) currentContext() slot.Context {
	if s.Context == nil {
		return slot.Context{}
	}
	return s.Context()
}

// chrome draws the 36 DIP title bar. The app supplies the leading and trailing
// controls; the title stays centered when neither pushes it.
func (s *Shell) chrome(c *ui.Context) {
	t := theme.T(c)
	bar := ui.Row(c).Height(ChromeHeight).AlignItems(ui.Center).
		Background(t.Color.Bg.Sunken).DragWindow()
	bar.Children(func() {
		if s.ChromeStart != nil {
			lead := ui.Row(c).Grow(1).Padding(0, 12).AlignItems(ui.Center)
			lead.Children(func() {
				s.ChromeStart(c)
				if s.Title != "" {
					comp.Text(c, comp.TextProps{Text: s.Title, Style: t.Text.Label, Color: t.Color.Fg.Muted}).Grow(1)
				} else {
					ui.Spacer(c).Grow(1)
				}
			})
		} else {
			ui.Row(c).Width(72) // keeps the title centered next to the controls
			comp.Text(c, comp.TextProps{Text: s.Title, Style: t.Text.Label, Color: t.Color.Fg.Muted}).Grow(1)
			ui.Row(c).Width(72)
		}
		if s.ChromeEnd != nil {
			s.ChromeEnd(c)
		}
	})
}

// sidebar draws the sections, their footer and the footer overflow.
func (s *Shell) sidebar(c *ui.Context) {
	t := theme.T(c)
	col := ui.Column(c).Width(SidebarWidth).FillHeight()
	col.Children(func() {
		ui.Column(c).Grow(1).Padding(0, 4).Gap(t.Space.Px2).Children(func() {
			for _, e := range s.Slots.Render(c, contract.SlotSidebarSection, s.currentContext()) {
				_ = e
			}
		})
		footer := s.Slots.Contributions(contract.SlotSidebarFooter, s.currentContext())
		shown, overflow := slot.Take(slot.Cardinality{Kind: slot.Overflow, N: SidebarFooterOverflow}, footer)
		row := ui.Row(c).Padding(0, 8, 8, 8).Gap(t.Space.Px2).AlignItems(ui.Center)
		row.Children(func() {
			for _, contrib := range shown {
				if contrib.Render != nil {
					contrib.Render(c, s.currentContext())
				}
			}
			if len(overflow) > 0 {
				btn := comp.IconButton(c, comp.IconButtonProps{Icon: icon.More, Variant: comp.Ghost, A11yName: locales.WbMore()})
				if btn.Clicked() {
					s.footerMore = !s.footerMore
				}
				if s.footerMore {
					ui.PopoverBase(c, btn, &s.footerMore, func(panel ui.Element) {
						panel = comp.MenuPanel(c, panel, 0)
						panel.Children(func() {
							for _, contrib := range overflow {
								if contrib.Render != nil {
									contrib.Render(c, s.currentContext())
								}
							}
						})
					})
				}
			}
		})
	})
}

// content draws the main card and, beside it, the dock.
func (s *Shell) content(c *ui.Context) {
	t := theme.T(c)
	gapStart := float32(0)
	if !s.State.SidebarOpen {
		gapStart = OuterGap
	}
	if !s.State.DockOpen {
		s.mainCard(c, gapStart, OuterGap)
		return
	}
	if s.State.DockFullscreen {
		box := ui.Box(c).Grow(1).Padding(0, OuterGap, OuterGap, gapStart)
		box.Children(func() {
			card := ui.Box(c).Fill().Radius(MainRadius).Clip().Background(t.Color.Bg.Canvas)
			card.Children(func() { s.dock(c) })
		})
		return
	}
	if s.State.DockWidth <= 0 {
		s.State.DockWidth = 560
	}
	ui.Split(c, &s.State.DockWidth, func() {
		s.mainCard(c, gapStart, 0)
	}, func() {
		box := ui.Box(c).Fill().Padding(0, OuterGap, OuterGap, 0)
		box.Children(func() {
			card := ui.Box(c).Fill().Radius(MainRadius).Clip().Background(t.Color.Bg.Canvas)
			card.Children(func() { s.dock(c) })
		})
	}).SplitGap(OuterGap).SplitSecond().SplitLimits(ui.SplitLimits{
		FirstMin:  DockMainMinWidth,
		SecondMin: DockMinWidth,
		SecondMax: DockMaxWidth,
	}).Fill()
}

// mainCard draws the floating content card.
func (s *Shell) mainCard(c *ui.Context, start, end float32) {
	t := theme.T(c)
	box := ui.Box(c).Grow(1).Padding(0, end, OuterGap, start)
	box.Children(func() {
		card := ui.Box(c).Fill().Radius(MainRadius).Clip().Background(t.Color.Bg.Canvas)
		card.Children(func() { s.page(c) })
	})
}

// page draws the contribution registered for the current path. An exact key
// wins; a key ending in "/*" matches its prefix (so a feature can register
// /chat/* once); "*" is the fallback page.
func (s *Shell) page(c *ui.Context) {
	ctx := s.currentContext()
	path := route.RouteFor(s.Router.Path())
	list := s.Slots.Contributions(contract.SlotRoutePage, ctx)
	for _, contrib := range list {
		if contrib.Key == path && contrib.Render != nil {
			contrib.Render(c, ctx)
			return
		}
	}
	for _, contrib := range list {
		if strings.HasSuffix(contrib.Key, "/*") &&
			strings.HasPrefix(path, strings.TrimSuffix(contrib.Key, "*")) && contrib.Render != nil {
			contrib.Render(c, ctx)
			return
		}
	}
	for _, contrib := range list {
		if contrib.Key == "*" && contrib.Render != nil {
			contrib.Render(c, ctx)
			return
		}
	}
	pattern.EmptyState(c, pattern.EmptyStateProps{
		Icon:        icon.File,
		Title:       locales.WbNoPageForRoute(),
		Description: path,
	})
}

// dock draws the auxiliary dock: a 40 DIP strip over the active pane, or the
// launcher when the user has not opened a pane yet. The strip lists the panes
// the user opened, not every pane the slots offer; the launcher and the add
// menu are where panes come from.
func (s *Shell) dock(c *ui.Context) {
	panels := s.Slots.Contributions(contract.SlotDockPanel, s.currentContext())
	byID := make(map[string]slot.Contribution, len(panels))
	for _, p := range panels {
		byID[p.ID] = p
	}
	s.syncDockTabs(byID)

	col := ui.Column(c).Fill()
	col.Children(func() {
		s.dockStrip(c, panels, byID)
		if len(s.State.DockTabs) == 0 {
			s.dockLauncher(c, panels)
			return
		}
		active := byID[s.State.DockTabs[s.State.ActiveDockTab]]
		if active.Render == nil {
			return
		}
		ui.Box(c).Grow(1).Clip().Children(func() {
			active.Render(c, s.currentContext())
		})
	})
}

// syncDockTabs drops tabs whose pane went away (a plugin unloaded) and keeps
// the selection on a real tab. No tabs mean the launcher.
func (s *Shell) syncDockTabs(byID map[string]slot.Contribution) {
	kept := s.State.DockTabs[:0]
	for _, id := range s.State.DockTabs {
		if _, ok := byID[id]; ok {
			kept = append(kept, id)
		}
	}
	s.State.DockTabs = kept
	switch {
	case len(kept) == 0:
		s.State.ActiveDockTab = -1
	case s.State.ActiveDockTab < 0 || s.State.ActiveDockTab >= len(kept):
		s.State.ActiveDockTab = 0
	}
}

// dockStrip draws the tab strip: the open tabs, the add and fullscreen
// controls, and the dock's own toggle at the trailing edge. With no pane open
// the strip holds only the toggle, above the launcher.
func (s *Shell) dockStrip(c *ui.Context, panels []slot.Contribution, byID map[string]slot.Contribution) {
	t := theme.T(c)
	strip := ui.Row(c).Height(DockTabsHeight).FillWidth().
		Padding(0, t.Space.Px16, 0, t.Space.Px12).Gap(t.Space.Px4).AlignItems(ui.Center)
	strip.Children(func() {
		if len(s.State.DockTabs) == 0 {
			ui.Row(c).Grow(1)
		} else {
			ui.ScrollHorizontal(c).Grow(1).Children(func() {
				ui.Row(c).Gap(t.Space.Px4).AlignItems(ui.Center).Children(func() {
					for i, id := range s.State.DockTabs {
						s.dockTab(c, i, byID[id])
					}
				})
			})
			s.dockAddButton(c, panels)
			s.dockFullscreenButton(c)
		}
		toggle := comp.IconButton(c, comp.IconButtonProps{
			Icon: icon.PanelRight, Size: comp.SizeSM, Variant: comp.Ghost,
			A11yName: locales.WbCloseDock(),
		})
		if toggle.Clicked() {
			s.State.DockOpen = false
		}
	})
}

// dockTab is one open pane: icon and label, the active face, and a close
// control that appears under the pointer.
func (s *Shell) dockTab(c *ui.Context, index int, p slot.Contribution) {
	t := theme.T(c)
	title := tabLabel(p)
	active := s.State.ActiveDockTab == index
	row := ui.Row(c).Height(DockTabHeight).MinWidth(DockTabMinWidth).MaxWidth(DockTabMaxWidth).
		Radius(t.Space.Px6).Padding(0, t.Space.Px2).Gap(t.Space.Px2).AlignItems(ui.Center)
	switch {
	case active:
		row.Background(t.Color.State.SelectedInactive)
	case row.Hovered():
		row.Background(t.Color.State.Hover)
	}
	row.Children(func() {
		color := t.Color.Fg.Muted
		if active {
			color = t.Color.Fg.Default
		}
		selectTab := ui.ButtonBase(c).Height(DockTabHeight).Grow(1).Radius(t.Space.Px4).
			Padding(0, t.Space.Px4).Gap(t.Space.Px4).AlignItems(ui.Center).Label(title)
		selectTab.Children(func() {
			comp.Icon(c, comp.IconProps{Name: dockIcon(p), Size: t.Size.IconSM, Color: color})
			comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Label, Color: color, MaxLines: 1})
		})
		if selectTab.Clicked() {
			s.State.ActiveDockTab = index
		}
		if row.Hovered() {
			closeTab := ui.ButtonBase(c).Size(DockTabClose, DockTabClose).
				Radius(t.Space.Px4).Center().Label(locales.WbDockCloseTab())
			closeTab.Children(func() {
				comp.Icon(c, comp.IconProps{Name: icon.Close, Size: t.Size.IconSM, Color: color})
			})
			if closeTab.Clicked() {
				s.State.closeDockTab(p.ID)
			}
		}
	})
}

// dockAddButton opens the add menu: the panes that are not open yet.
func (s *Shell) dockAddButton(c *ui.Context, panels []slot.Contribution) {
	t := theme.T(c)
	btn := comp.IconButton(c, comp.IconButtonProps{
		Icon: icon.Plus, Size: comp.SizeSM, Variant: comp.Ghost,
		A11yName: locales.WbDockNewTab(),
	})
	if btn.Clicked() {
		s.dockAdd = !s.dockAdd
	}
	if !s.dockAdd {
		return
	}
	open := make(map[string]bool, len(s.State.DockTabs))
	for _, id := range s.State.DockTabs {
		open[id] = true
	}
	ui.PopoverBase(c, btn, &s.dockAdd, func(panel ui.Element) {
		panel = comp.MenuPanel(c, panel, 0)
		panel.Children(func() {
			list := comp.MenuRowList(c)
			list.Children(func() {
				for _, p := range panels {
					if open[p.ID] {
						continue
					}
					p := p
					title := tabLabel(p)
					row := ui.ButtonBase(c).Label(title)
					row.Children(func() {
						comp.Icon(c, comp.IconProps{Name: dockIcon(p), Size: t.Size.IconSM})
						comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Label})
					})
					if comp.MenuRow(c, row, comp.MenuRowProps{}) {
						s.dockAdd = false
						s.openDockTab(p.ID)
					}
				}
			})
		})
	})
}

// dockFullscreenButton toggles the dock between the side card and the card
// that takes the conversation's width.
func (s *Shell) dockFullscreenButton(c *ui.Context) {
	name := icon.Maximize2
	label := locales.WbDockFullscreen()
	if s.State.DockFullscreen {
		name = icon.Minimize2
		label = locales.WbDockExitFullscreen()
	}
	btn := comp.IconButton(c, comp.IconButtonProps{
		Icon: name, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: label,
	})
	if btn.Clicked() {
		s.State.DockFullscreen = !s.State.DockFullscreen
	}
}

// dockLauncher is the no-pane state: the centred column of 44 DIP offers.
func (s *Shell) dockLauncher(c *ui.Context, panels []slot.Contribution) {
	t := theme.T(c)
	if len(panels) == 0 {
		pattern.EmptyState(c, pattern.EmptyStateProps{Icon: icon.Component, Title: locales.WbNoPanels()})
		return
	}
	ui.Column(c).Fill().Center().Padding(t.Space.Px24).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(DockLauncherWidth).Gap(t.Space.Px2).Children(func() {
			for _, p := range panels {
				p := p
				title := tabLabel(p)
				row := ui.ButtonBase(c).Height(DockLauncherRowHeight).FillWidth().
					Radius(t.Radius.Control).Padding(t.Space.Px8, t.Space.Px12).
					Gap(t.Space.Px12).AlignItems(ui.Center).Label(title)
				if row.Hovered() {
					row.Background(t.Color.State.Hover)
				} else {
					row.Background(t.Color.Bg.Shelf)
				}
				row.Children(func() {
					comp.Icon(c, comp.IconProps{Name: dockIcon(p), Size: t.Size.IconMD, Color: t.Color.Fg.Muted})
					comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Body, MaxLines: 1})
				})
				if row.Clicked() {
					s.openDockTab(p.ID)
				}
			}
		})
	})
}

// openDockTab opens a pane the user chose and tells the app to load it.
func (s *Shell) openDockTab(id string) {
	s.State.OpenDockTab(id)
	if s.OnDockTabOpen != nil {
		s.OnDockTabOpen(id)
	}
}

// dockIcon is the pane's icon, with the generic pane glyph as a fallback for a
// contribution (a plugin, say) that names none.
func dockIcon(p slot.Contribution) icon.Name {
	name := icon.Name(p.Icon)
	if icon.SVG(name) == nil {
		return icon.Component
	}
	return name
}

// tabLabel is the contribution's tab title: its ID's last segment when it has
// no explicit title.
func tabLabel(c slot.Contribution) string {
	if c.Title != "" {
		return c.Title
	}
	if i := strings.LastIndex(c.ID, "."); i >= 0 && i+1 < len(c.ID) {
		return c.ID[i+1:]
	}
	return c.ID
}

// statusbar draws the leading and trailing status items.
func (s *Shell) statusbar(c *ui.Context) {
	t := theme.T(c)
	items := s.Slots.Contributions(contract.SlotStatusbarItem, s.currentContext())
	split := func(group string) []slot.Contribution {
		var out []slot.Contribution
		for _, c := range items {
			if c.Group == group {
				out = append(out, c)
			}
		}
		return out
	}
	bar := ui.Row(c).Height(StatusBarHeight).Padding(0, 12).Gap(t.Space.Px12).
		AlignItems(ui.Center).Background(t.Color.Bg.Sunken)
	bar.Children(func() {
		leading, overflowLeading := slot.Take(slot.Cardinality{Kind: slot.Overflow, N: StatusBarOverflow}, split(contract.GroupLeading))
		for _, contrib := range leading {
			if contrib.Render != nil {
				contrib.Render(c, s.currentContext())
			}
		}
		if len(overflowLeading) > 0 {
			comp.Text(c, comp.TextProps{Text: "+" + itoa(len(overflowLeading)), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
		ui.Row(c).Grow(1)
		trailing, overflowTrailing := slot.Take(slot.Cardinality{Kind: slot.Overflow, N: StatusBarOverflow}, split(contract.GroupTrailing))
		for _, contrib := range trailing {
			if contrib.Render != nil {
				contrib.Render(c, s.currentContext())
			}
		}
		if len(overflowTrailing) > 0 {
			comp.Text(c, comp.TextProps{Text: "+" + itoa(len(overflowTrailing)), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// SortedDiagnostics returns slot diagnostics in a stable order, for the dev
// inspector.
func SortedDiagnostics(r *slot.Registry) []slot.Diagnostic {
	out := r.Diagnostics()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Slot != out[j].Slot {
			return out[i].Slot < out[j].Slot
		}
		return out[i].ID < out[j].ID
	})
	return out
}
