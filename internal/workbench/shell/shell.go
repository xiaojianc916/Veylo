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
	// ActiveDockTab is the selected dock panel index.
	ActiveDockTab int
	// Statusbar shows the bottom strip when true.
	Statusbar bool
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
	// Overlays builds dialogs, popovers and toasts after the shell.
	Overlays func(c *ui.Context)
	// Palette is the command palette state. Nil disables the palette.
	Palette *icommand.State

	footerMore bool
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
	bar := ui.Row(c).Height(ChromeHeight).Padding(0, 12).AlignItems(ui.Center).
		Background(t.Color.Bg.Sunken).DragWindow()
	bar.Children(func() {
		if s.ChromeStart != nil {
			s.ChromeStart(c)
			if s.Title != "" {
				comp.Text(c, comp.TextProps{Text: s.Title, Style: t.Text.Label, Color: t.Color.Fg.Muted}).Grow(1)
			} else {
				ui.Spacer(c).Grow(1)
			}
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

// dock draws the tab strip and the active panel.
func (s *Shell) dock(c *ui.Context) {
	t := theme.T(c)
	panels := s.Slots.Contributions(contract.SlotDockPanel, s.currentContext())
	col := ui.Column(c).Fill()
	col.Children(func() {
		tabs := ui.Row(c).Height(DockTabsHeight).Padding(0, 8).Gap(t.Space.Px2).
			AlignItems(ui.Center).Background(t.Color.Bg.Surface)
		tabs.Children(func() {
			if len(panels) == 0 {
				ui.Row(c).Grow(1)
			}
			for i, panel := range panels {
				index := i
				label := tabLabel(panel)
				tab := ui.ButtonBase(c)
				tab.Padding(t.Space.Px6, t.Space.Px8).Radius(t.Space.Px6).Gap(t.Space.Px4).
					AlignItems(ui.Center)
				if s.State.ActiveDockTab == index {
					tab.Background(t.Color.Bg.Canvas).TextColor(t.Color.Fg.Default)
				} else {
					tab.TextColor(t.Color.Fg.Muted)
				}
				if tab.Hovered() {
					tab.Background(t.Color.State.Hover)
				}
				tab.Children(func() {
					comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Label})
				})
				if tab.Clicked() {
					s.State.ActiveDockTab = index
				}
			}
			ui.Row(c).Grow(1)
			full := comp.IconButton(c, comp.IconButtonProps{Icon: icon.Maximize2, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.WbToggleDockSize()})
			if full.Clicked() {
				s.State.DockFullscreen = !s.State.DockFullscreen
			}
			closeBtn := comp.IconButton(c, comp.IconButtonProps{Icon: icon.Close, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.WbCloseDock()})
			if closeBtn.Clicked() {
				s.State.DockOpen = false
			}
		})
		if s.State.ActiveDockTab < 0 || s.State.ActiveDockTab >= len(panels) {
			s.State.ActiveDockTab = 0
		}
		if len(panels) == 0 {
			pattern.EmptyState(c, pattern.EmptyStateProps{Icon: icon.Component, Title: locales.WbNoPanels()})
			return
		}
		ui.Box(c).Grow(1).Clip().Children(func() {
			if active := panels[s.State.ActiveDockTab]; active.Render != nil {
				active.Render(c, s.currentContext())
			}
		})
	})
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
