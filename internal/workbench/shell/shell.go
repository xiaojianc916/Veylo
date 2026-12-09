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
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	icommand "github.com/egoist/mygo/ui/command"
	"veylo/internal/locales"

	"veylo/internal/contract"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
	"veylo/internal/workbench/command"
	"veylo/internal/workbench/dispatch"
	"veylo/internal/workbench/route"
	"veylo/internal/workbench/slot"
)

// shellLayoutDuration is the reference's curve for opening, closing and
// resizing the cards.
const shellLayoutDuration = 220 * time.Millisecond

// State is the shell state the app owns. It lives on the UI thread; make it
// with NewState.
//
// The fields stay plain values the app reads and writes as before. The
// exceptions are SidebarWidth and DockWidth, which the layout follows as
// signals, and Rev, which tells the view that a field changed: a view runs
// once per mount, so the regions state decides follow Rev.
type State struct {
	SidebarOpen bool
	// SidebarWidth is the sidebar's width in DIPs, followed by its column and
	// the divider the user drags.
	SidebarWidth *ui.Signal[float32]
	// ExpandedGroups remembers which sidebar groups the user expanded, keyed
	// by group ID; it is shell chrome, not a feature's page state.
	ExpandedGroups map[string]bool
	DockOpen       bool
	// DockWanted is the user's intent. DockOpen is the computed visibility, so
	// a detour through a route without a dock does not forget the intent.
	DockWanted     bool
	DockFullscreen bool
	// DockWidth is the resizable dock width in DIPs, followed by the split.
	DockWidth *ui.Signal[float32]
	// DockTabs are the panes the user opened, by contribution ID, in tab
	// order. An empty list shows the launcher.
	DockTabs []string
	// ActiveDockTab is the selected index in DockTabs; -1 means no pane is
	// open and the launcher shows.
	ActiveDockTab int
	// Statusbar shows the bottom strip when true.
	Statusbar bool
	// Rev changes whenever a field above changes: the app bumps it through
	// Refresh (its per-frame invalidate does), and the shell's regions are made
	// again so they read the new values.
	Rev *ui.Signal[uint64]
}

// NewState returns the shell state with its signals made.
func NewState() *State {
	s := &State{ExpandedGroups: map[string]bool{}}
	s.ensure()
	return s
}

// ensure makes the signals and maps of a state built as a literal, so a zero
// State still draws.
func (s *State) ensure() {
	if s.ExpandedGroups == nil {
		s.ExpandedGroups = map[string]bool{}
	}
	if s.SidebarWidth == nil {
		s.SidebarWidth = ui.NewSignal[float32](SidebarDefaultWidth)
	}
	if s.DockWidth == nil {
		s.DockWidth = ui.NewSignal[float32](DockWidth)
	}
	if s.Rev == nil {
		s.Rev = ui.NewSignal[uint64](0)
	}
}

// Refresh tells the shell's regions that a field of the state changed. Call it
// from a handler after writing one; the app's invalidate does too.
func (s *State) Refresh() {
	s.ensure()
	s.Rev.Update(func(n uint64) uint64 { return n + 1 })
}

// OpenDockTab opens a pane in the dock, or focuses it when it is already open.
func (s *State) OpenDockTab(id string) {
	s.ensure()
	for i, tab := range s.DockTabs {
		if tab == id {
			s.ActiveDockTab = i
			s.Refresh()
			return
		}
	}
	s.DockTabs = append(s.DockTabs, id)
	s.ActiveDockTab = len(s.DockTabs) - 1
	s.Refresh()
}

// closeDockTab removes a pane and keeps its neighbour selected.
func (s *State) closeDockTab(id string) {
	s.ensure()
	for i, tab := range s.DockTabs {
		if tab != id {
			continue
		}
		s.DockTabs = append(s.DockTabs[:i:i], s.DockTabs[i+1:]...)
		if s.ActiveDockTab > i || s.ActiveDockTab == len(s.DockTabs) {
			s.ActiveDockTab--
		}
		s.Refresh()
		return
	}
}

type Shell struct {
	Title    string
	State    *State
	Router   *route.Router
	Slots    *slot.Registry
	Resolver *theme.Resolver
	Commands *command.Registry
	Dispatch *dispatch.Dispatcher
	// Inputs returns the current theme inputs.
	Inputs func() theme.Inputs
	// InputsFor is Inputs when the caller needs the frame's context (the
	// system's dark mode, the desktop preferences). It wins over Inputs.
	InputsFor func() theme.Inputs
	// Context returns the values slot expressions read.
	Context func() slot.Context
	// ChromeStart builds the controls at the left of the title bar; nil leaves
	// the title centered between two equal spacers.
	ChromeStart func()
	// ChromeEnd builds the window controls at the right of the title bar.
	ChromeEnd func()
	// OnDockTabOpen runs when the user opens a pane from the dock's launcher
	// or add menu, so the app can load that pane's data.
	OnDockTabOpen func(id string)
	// DockToggle draws the page's dock open/close control. The shell pins it to
	// the window's top-right, above the cards, as the reference does.
	DockToggle func()
	// DockToggleShown reports whether the page wants that control; nil always
	// shows it.
	DockToggleShown func() bool
	// Overlays builds dialogs, popovers and toasts after the shell.
	Overlays func()
	// Palette is the command palette state. Nil disables the palette.
	Palette *icommand.State

	footerMore *ui.Signal[bool]
	dockAdd    *ui.Signal[bool]
	// dockDragging and sidebarDragging hold a resize in progress, so the
	// edge follows the pointer without the layout curve lagging behind it.
	dockDragging    *ui.Signal[bool]
	sidebarDragging *ui.Signal[bool]
}

// ensure makes the shell's own open signals, so a Shell built as a literal
// still shows its menus.
func (s *Shell) ensure() {
	if s.footerMore == nil {
		s.footerMore = ui.NewSignal(false)
	}
	if s.dockAdd == nil {
		s.dockAdd = ui.NewSignal(false)
	}
	if s.dockDragging == nil {
		s.dockDragging = ui.NewSignal(false)
	}
	if s.sidebarDragging == nil {
		s.sidebarDragging = ui.NewSignal(false)
	}
}

func (s *Shell) View() {
	if s.Slots == nil || s.Resolver == nil || s.State == nil || s.Router == nil {
		return
	}
	s.State.ensure()
	s.ensure()
	// The page follows the router's own signal; Sync only announces the path to
	// the subscribers once as the shell mounts, so it is not a binding.
	ui.Untrack(func() struct{} {
		s.Router.Sync()
		return struct{}{}
	})
	// The theme inputs are read once as the shell mounts; the regions settle
	// their own scope when they are made again.
	res := s.Resolver.BeginResolved(ui.Untrack(s.currentInputs))
	defer theme.Exit()
	t := res.Tokens

	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(t.Color.Bg.Sunken))
	root.Children(func() {
		s.chrome()
		body := ui.Row().Style(style.Grow(1), style.Align(style.Stretch), style.Position(style.Relative))
		body.Children(func() {
			s.sidebarPane()
			s.content()
			ui.Show(func() bool {
				s.State.Rev.Get()
				return s.State.SidebarOpen
			}, func() {
				s.themed(s.sidebarSplitter)
			})
			if s.DockToggle != nil {
				ui.Show(func() bool {
					s.State.Rev.Get()
					if s.State.DockFullscreen {
						return false
					}
					return s.DockToggleShown == nil || s.DockToggleShown()
				}, func() {
					s.themed(s.dockToggleControl)
				})
			}
		})
		s.statusbarRegion()
		if s.Overlays != nil {
			s.Overlays()
		}
		if s.Palette != nil && s.Commands != nil {
			// The palette is always mounted and shows while its Open signal is
			// true; a choice closes it before the command runs, so a command
			// that opens a dialog sees a closed palette.
			command.Palette(s.Commands, s.currentContext(), s.Palette, func(cmd command.Command) {
				if cmd.Run != nil {
					_ = cmd.Run(context.Background(), command.Args{})
				}
			})
		}
	})
}

// themed runs fn under the theme resolved from the current inputs. mygo makes
// the branches of Show, the rows of For and the body of Dynamic after the
// view's first run, when the caller's token scope is no longer on the stack.
func (s *Shell) themed(fn func()) {
	theme.PushScope(s.Resolver.Resolve(s.currentInputs()))
	defer theme.PopScope()
	fn()
}

func (s *Shell) currentInputs() theme.Inputs {
	var in theme.Inputs
	switch {
	case s.InputsFor != nil:
		in = s.InputsFor()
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

// gapStart is the main card's inset from the window's start edge: the sidebar
// carries it while it shows. It reads Rev, so a binding following it reads the
// state the app changed.
func (s *Shell) gapStart() float32 {
	s.State.Rev.Get()
	if s.State.SidebarOpen {
		return 0
	}
	return OuterGap
}

// chrome draws the 36 DIP title bar. The app supplies the leading and trailing
// controls; the title stays centered when neither pushes it.
func (s *Shell) chrome() {
	t := theme.T()
	bar := ui.Row().Style(style.Height(ChromeHeight), style.Align(style.Center), style.Background(t.Color.Bg.Sunken)).DragWindow()
	bar.Children(func() {
		if s.ChromeStart != nil {
			lead := ui.Row().Style(style.Grow(1), style.Padding(0, 12), style.Align(style.Center))
			lead.Children(func() {
				s.ChromeStart()
				if s.Title != "" {
					comp.Text(comp.TextProps{Text: s.Title, Style: t.Text.Label, Color: t.Color.Fg.Muted}).Style(style.Grow(1))
				} else {
					ui.Spacer().Style(style.Grow(1))
				}
			})
		} else {
			ui.Row().Style(style.Width(72)) // keeps the title centered next to the controls
			comp.Text(comp.TextProps{Text: s.Title, Style: t.Text.Label, Color: t.Color.Fg.Muted}).Style(style.Grow(1))
			ui.Row().Style(style.Width(72))
		}
		if s.ChromeEnd != nil {
			s.ChromeEnd()
		}
	})
}

// sidebarRegion makes the sidebar again as the state changes, so the app can
// show and hide it by writing SidebarOpen and bumping Rev.
// sidebarPane is the sidebar's column. Its width follows the open state and
// the divider, and glides over the layout curve; the content keeps its
// intended width inside the clip, so closing and opening slide it rather than
// reflowing its rows every frame.
func (s *Shell) sidebarPane() {
	width := func() float32 {
		s.State.Rev.Get()
		if !s.State.SidebarOpen {
			return 0
		}
		return s.State.SidebarWidth.Get()
	}
	pane := ui.Box().Style(
		style.Position(style.Relative),
		style.Width(width),
		style.Height(style.Fill),
		ui.Animate(layoutTransition()),
	)
	pane.Children(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip)).Children(func() {
			ui.Show(func() bool {
				s.State.Rev.Get()
				return s.State.SidebarOpen
			}, func() {
				s.themed(s.sidebar)
			})
		})
		ui.Show(func() bool {
			s.State.Rev.Get()
			return s.State.SidebarOpen
		}, func() {
			s.themed(s.sidebarSplitter)
		})
	})
}

func (s *Shell) sidebar() {
	t := theme.T()
	col := ui.Column().Style(style.Width(s.State.SidebarWidth), style.Height(style.Fill))
	col.Children(func() {
		ui.Column().Style(style.Grow(1), style.Padding(0, 4), style.Gap(t.Space.Px2)).Children(func() {
			for _, e := range s.Slots.Render(contract.SlotSidebarSection, s.currentContext()) {
				_ = e
			}
		})
		footer := s.Slots.Contributions(contract.SlotSidebarFooter, s.currentContext())
		shown, overflow := slot.Take(slot.Cardinality{Kind: slot.Overflow, N: SidebarFooterOverflow}, footer)
		row := ui.Row().Style(style.Width(style.Fill), style.Padding(0, 8, 8, 8), style.Gap(t.Space.Px2), style.Align(style.Center))
		row.Children(func() {
			// The footer actions sit at the trailing edge, away from the thread
			// list above them.
			ui.Spacer().Style(style.Grow(1))
			for _, contrib := range shown {
				if contrib.Render != nil {
					s.Slots.RenderOne(contrib, s.currentContext())
				}
			}
			if len(overflow) > 0 {
				btn := comp.IconButton(comp.IconButtonProps{Icon: icon.More, Variant: comp.Ghost, A11yName: locales.WbMore()})
				btn.OnClick(func() {
					s.footerMore.Set(!s.footerMore.Peek())
				})
				ui.PopoverBase(btn, s.footerMore, func(panel ui.Element) {
					s.themed(func() {
						panel = comp.MenuPanel(panel, 0)
						panel.Children(func() {
							for _, contrib := range overflow {
								if contrib.Render != nil {
									s.Slots.RenderOne(contrib, s.currentContext())
								}
							}
						})
					})
				})
			}
		})
	})
}

// dockToggleControl pins the page's dock toggle to the window's top-right
// corner, over the cards, as the reference's conversation control is.
func (s *Shell) dockToggleControl() {
	ui.Box().Style(
		style.Position(style.Absolute),
		style.Top(OuterGap), style.Right(OuterGap+MainRadius),
		style.ZIndex(3), style.Align(style.Center), style.Justify(style.Center),
	).Children(s.DockToggle)
}

// sidebarSplitter is the edge between the sidebar and the main card: a grab
// area straddling the boundary, and the reference's grip, a 1.5 DIP line that
// fades at both ends and appears under the pointer or while dragging.
func (s *Shell) sidebarSplitter() {
	t := theme.T()
	c := ui.Current()
	width := s.State.SidebarWidth
	hovered := ui.NewSignal(false)
	dragging := s.sidebarDragging
	var session struct {
		active    bool
		fromX     float32
		fromWidth float32
	}
	box := ui.Box().Style(
		style.Position(style.Absolute),
		style.Right(-SidebarSplitterHit/2),
		style.Top(0), style.Bottom(0), style.Width(SidebarSplitterHit),
		style.Cursor(style.CursorResizeEW), style.ZIndex(2),
	)
	// The grip fades in and out over the reference's 0.22s curve, after its
	// 50ms hover delay, so grazing the edge does not flash it; it is painted
	// at rest too, so the fade has something to show.
	box = box.Style(ui.LiveOpacity(splitterReveal(func() bool { return hovered.Get() || dragging.Get() })))
	box = box.Role(ui.RoleSplitter).Label(locales.WbResizeSidebar())
	box.OnHover(func(in bool) { hovered.Set(in) })
	box.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			session.active, session.fromX, session.fromWidth = true, ev.Window.X, width.Peek()
			dragging.Set(true)
		case ui.PointerMove:
			if !session.active {
				return
			}
			size := session.fromWidth + ev.Window.X - session.fromX
			// The edge follows the pointer, not the layout curve.
			c.DisableAnimations()
			width.Set(max(SidebarMinWidth, min(SidebarMaxWidth, size)))
		case ui.PointerRelease, ui.PointerCancel:
			session.active = false
			dragging.Set(false)
		}
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		drawSplitterGrip(t, p, r)
	})
}

// layoutTransition is the reference's curve for a card's width: 0.22s on the
// same cubic bezier as the rest of the shell.
func layoutTransition() *ui.Transition {
	return &ui.Transition{
		Size:      true,
		Animation: ui.Animation{Duration: shellLayoutDuration, Ease: ui.CubicBezier(0.2, 0, 0, 1)},
	}
}

// splitterReveal fades a splitter's grip like the reference: the layout curve
// after the hover delay, and at once for the other motion settings.
func splitterReveal(active func() bool) *ui.Animated {
	return ui.AnimateTo(func() float32 {
		if active() {
			return 1
		}
		return 0
	}, ui.Animation{
		Duration: shellLayoutDuration, Ease: ui.CubicBezier(0.2, 0, 0, 1),
		Delay: 50 * time.Millisecond, NonMotion: true,
	})
}

// drawSplitterGrip paints the reference's grip: a 1.5 DIP line centred in the
// grab area, inset 6% at both ends, with 22% of the foreground mixed into the
// translucent divider colour.
func drawSplitterGrip(t *token.Set, p *ui.Painter, r ui.Rect) {
	const grip float32 = 1.5
	line := ui.Rect{
		X: r.X + (r.W-grip)/2,
		Y: r.Y + r.H*0.06,
		W: grip, H: r.H * 0.88,
	}
	ink := t.Color.Border.Default.MixOklab(t.Color.Fg.Default, 0.22)
	p.FillGradient(line, ui.LinearGradient{
		Stops: []ui.GradientStop{
			{Color: ink.Alpha(0), At: 0},
			{Color: ink, At: 0.5},
			{Color: ink.Alpha(0), At: 1},
		},
		Angle: 180,
	}, grip/2)
}

// content lays out the main card and the dock as the state says. The branches
// follow Rev but are made again only when the shape actually changes, so the
// page in the main card keeps its state while an unrelated invalidate bumps
// Rev.
func (s *Shell) content() {
	ui.Show(func() bool {
		s.State.Rev.Get()
		return !s.State.DockFullscreen
	}, func() {
		s.themed(s.workspaceContent)
	}, func() {
		s.themed(s.fullscreenContent)
	})
}

// workspaceContent lays the main card and the dock card side by side. Both are
// mounted whichever the dock state: opening and closing only moves the dock's
// width, so the page keeps its state and the cards glide instead of jumping.
func (s *Shell) workspaceContent() {
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		s.mainCard(s.gapStart, s.dockInset)
		s.dockPane()
	})
}

// dockInset is the main card's trailing gap: the dock owns it while open.
func (s *Shell) dockInset() float32 {
	if s.State.DockOpen {
		return 0
	}
	return OuterGap
}

// mainCard is the conversation's card: the page fills it, and its inset follows
// the sidebar and the dock.
func (s *Shell) mainCard(start func() float32, end func() float32) {
	t := theme.T()
	box := ui.Box().Style(style.Grow(1), style.Padding(func() style.Edges {
		return style.Pad(0, end(), OuterGap, start())
	}))
	box.Children(func() {
		card := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(MainRadius), style.Overflow(style.Clip), style.Background(t.Color.Bg.Canvas))
		card.Children(func() { s.page() })
	})
}

// dockPane is the dock's column. Its width follows the divider and the open
// state, and glides over the reference's layout curve except while the user
// drags the edge, where it must stay under the pointer.
func (s *Shell) dockPane() {
	width := func() float32 {
		s.State.Rev.Get()
		if !s.State.DockOpen {
			return 0
		}
		// The pane holds the reference's gap on both sides of the dock card.
		return s.State.DockWidth.Get() + 2*OuterGap
	}
	pane := ui.Box().Style(
		style.Position(style.Relative),
		style.Width(width),
		style.Height(style.Fill),
		ui.Animate(layoutTransition()),
	)
	pane.Children(func() {
		ui.Box().Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.Padding(0, OuterGap, OuterGap, OuterGap), style.Overflow(style.Clip),
		).Children(func() {
			ui.Show(func() bool {
				s.State.Rev.Get()
				return s.State.DockOpen
			}, func() {
				s.themed(s.dockCard)
			})
		})
		ui.Show(func() bool {
			s.State.Rev.Get()
			return s.State.DockOpen
		}, func() {
			s.themed(s.dockSplitter)
		})
	})
}

// dockSplitter is the dock's leading edge: the same grab area and grip as the
// sidebar's, dragging the other way.
func (s *Shell) dockSplitter() {
	t := theme.T()
	c := ui.Current()
	width := s.State.DockWidth
	hovered := ui.NewSignal(false)
	dragging := s.dockDragging
	var session struct {
		active    bool
		fromX     float32
		fromWidth float32
	}
	box := ui.Box().Style(
		style.Position(style.Absolute),
		style.Left(-SidebarSplitterHit/2),
		style.Top(0), style.Bottom(0), style.Width(SidebarSplitterHit),
		style.Cursor(style.CursorResizeEW), style.ZIndex(2),
	)
	box = box.Style(ui.LiveOpacity(splitterReveal(func() bool { return hovered.Get() || dragging.Get() })))
	box = box.Role(ui.RoleSplitter).Label(locales.WbResizeDock())
	box.OnHover(func(in bool) { hovered.Set(in) })
	box.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			session.active, session.fromX, session.fromWidth = true, ev.Window.X, width.Peek()
			dragging.Set(true)
		case ui.PointerMove:
			if !session.active {
				return
			}
			size := session.fromWidth - (ev.Window.X - session.fromX)
			// The edge follows the pointer, not the layout curve.
			c.DisableAnimations()
			width.Set(max(DockMinWidth, min(DockMaxWidth, size)))
		case ui.PointerRelease, ui.PointerCancel:
			session.active = false
			dragging.Set(false)
		}
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		drawSplitterGrip(t, p, r)
	})
}

// fullscreenContent widens the dock card over the conversation card.
func (s *Shell) fullscreenContent() {
	box := ui.Box().Style(style.Grow(1), style.Padding(func() style.Edges {
		return style.Pad(0, OuterGap, OuterGap, s.gapStart())
	}))
	box.Children(func() { s.dockCard() })
}

func (s *Shell) dockCard() {
	t := theme.T()
	card := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(MainRadius), style.Overflow(style.Clip), style.Background(t.Color.Bg.Canvas))
	card.Children(func() { s.dockRegion() })
}

// dockRegion makes the dock again as the state changes; the dock keeps the
// panes the slots offer, which change as plugins come and go.
func (s *Shell) dockRegion() {
	ui.Dynamic(func() {
		s.State.Rev.Get()
		s.themed(s.dock)
	})
}

// page draws the contribution registered for the current path. An exact key
// wins; a key ending in "/*" matches its prefix (so a feature can register
// /chat/* once); "*" is the fallback page.
func (s *Shell) page() {
	ui.DynamicOn(func() string {
		return s.Router.PathTracked()
	}, func(path string) {
		s.themed(func() { s.pageFor(path) })
	})
}

func (s *Shell) pageFor(path string) {
	path = route.RouteFor(path)
	ctx := s.currentContext()
	list := s.Slots.Contributions(contract.SlotRoutePage, ctx)
	for _, contrib := range list {
		if contrib.Key == path && contrib.Render != nil {
			s.Slots.RenderOne(contrib, ctx)
			return
		}
	}
	for _, contrib := range list {
		if strings.HasSuffix(contrib.Key, "/*") &&
			strings.HasPrefix(path, strings.TrimSuffix(contrib.Key, "*")) && contrib.Render != nil {
			s.Slots.RenderOne(contrib, ctx)
			return
		}
	}
	for _, contrib := range list {
		if contrib.Key == "*" && contrib.Render != nil {
			s.Slots.RenderOne(contrib, ctx)
			return
		}
	}
	pattern.EmptyState(pattern.EmptyStateProps{
		Icon:        icon.File,
		Title:       locales.WbNoPageForRoute(),
		Description: path,
	})
}

// dock draws the auxiliary dock. The strip lists the panes the user opened, not
// every pane the slots offer; the launcher and the add menu supply panes.
func (s *Shell) dock() {
	panels := s.Slots.Contributions(contract.SlotDockPanel, s.currentContext())
	byID := make(map[string]slot.Contribution, len(panels))
	for _, p := range panels {
		byID[p.ID] = p
	}
	s.syncDockTabs(byID)

	col := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill))
	col.Children(func() {
		s.dockStrip(panels, byID)
		if len(s.State.DockTabs) == 0 {
			s.dockLauncher(panels)
			return
		}
		active := byID[s.State.DockTabs[s.State.ActiveDockTab]]
		if active.Render == nil {
			return
		}
		ui.Box().Style(style.Grow(1), style.Overflow(style.Clip)).Children(func() {
			s.Slots.RenderOne(active, s.currentContext())
		})
	})
}

// syncDockTabs drops tabs whose pane went away (a plugin unloaded) and keeps
// the selection on a real tab. No tabs mean the launcher. It runs as the dock
// is made, on the values the state already holds.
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

// dockStrip draws the tab strip. Opening a pane is its add control; closing
// the dock is the page's toggle at the main card's trailing edge.
func (s *Shell) dockStrip(panels []slot.Contribution, byID map[string]slot.Contribution) {
	t := theme.T()
	// The strip leaves the corner to the floating dock toggle: its width plus
	// the card's radius and a gap. Full screen takes the toggle away with it.
	right := MainRadius + t.Size.HitTarget + t.Space.Px4
	if s.State.DockFullscreen {
		right = MainRadius
	}
	strip := ui.Row().Style(style.Height(DockTabsHeight), style.Width(style.Fill), style.Padding(0, right, 0, t.Space.Px12), style.Gap(t.Space.Px4), style.Align(style.Center))
	strip.Children(func() {
		if len(s.State.DockTabs) == 0 {
			ui.Row().Style(style.Grow(1))
		} else {
			ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1)).Children(func() {
				ui.Row().Style(style.Gap(t.Space.Px4), style.Align(style.Center)).Children(func() {
					for i, id := range s.State.DockTabs {
						s.dockTab(i, byID[id])
					}
				})
			})
			s.dockAddButton(panels)
			s.dockFullscreenButton()
		}
	})
}

func (s *Shell) dockTab(index int, p slot.Contribution) {
	t := theme.T()
	title := tabLabel(p)
	active := s.State.ActiveDockTab == index
	color := t.Color.Fg.Muted
	if active {
		color = t.Color.Fg.Default
	}
	attrs := []style.Attr{
		style.Height(DockTabHeight), style.MinWidth(DockTabMinWidth), style.MaxWidth(DockTabMaxWidth),
		style.Radius(t.Space.Px6), style.Padding(0, t.Space.Px2), style.Gap(t.Space.Px2), style.Align(style.Center),
		style.Hover(style.Background(t.Color.State.Hover)),
	}
	if active {
		// The chosen tab keeps its face under the pointer: hover never hides the
		// selection.
		attrs = append(attrs,
			style.Background(t.Color.State.SelectedInactive),
			style.Hover(style.Background(t.Color.State.SelectedInactive)),
		)
	}
	row := ui.Row().Style(attrs...)
	hovered := ui.NewSignal(false)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		selectTab := ui.ButtonBase().Style(style.Height(DockTabHeight), style.Grow(1), style.Radius(t.Space.Px4), style.Padding(0, t.Space.Px4), style.Gap(t.Space.Px4), style.Align(style.Center)).Label(title)
		selectTab.Children(func() {
			comp.Icon(comp.IconProps{Name: dockIcon(p), Size: t.Size.IconSM, Color: color})
			comp.Text(comp.TextProps{Text: title, Style: t.Text.Label, Color: color, MaxLines: 1})
		})
		selectTab.OnClick(func() {
			s.State.ActiveDockTab = index
			s.State.Refresh()
		})
		// The cross appears under the pointer: an idle strip is icons and
		// titles only.
		ui.Show(hovered, func() {
			closeTab := ui.ButtonBase().Style(style.Width(DockTabClose), style.Height(DockTabClose), style.Radius(t.Space.Px4), style.Align(style.Center), style.Justify(style.Center)).Label(locales.WbDockCloseTab())
			closeTab.Children(func() {
				comp.Icon(comp.IconProps{Name: icon.Close, Size: t.Size.IconSM, Color: color})
			})
			closeTab.OnClick(func() {
				s.State.closeDockTab(p.ID)
			})
		})
	})
}

func (s *Shell) dockAddButton(panels []slot.Contribution) {
	t := theme.T()
	btn := comp.IconButton(comp.IconButtonProps{
		Icon: icon.Plus, Size: comp.SizeSM, Variant: comp.Ghost,
		A11yName: locales.WbDockNewTab(),
	})
	btn.OnClick(func() {
		s.dockAdd.Set(!s.dockAdd.Peek())
	})
	ui.PopoverBase(btn, s.dockAdd, func(panel ui.Element) {
		s.themed(func() {
			open := make(map[string]bool, len(s.State.DockTabs))
			for _, id := range s.State.DockTabs {
				open[id] = true
			}
			panel = comp.MenuPanel(panel, 0)
			panel.Children(func() {
				list := comp.MenuRowList()
				list.Children(func() {
					for _, p := range panels {
						if open[p.ID] {
							continue
						}
						p := p
						title := tabLabel(p)
						row := ui.ButtonBase().Label(title)
						comp.MenuRow(row, comp.MenuRowProps{
							OnClick: func() {
								s.dockAdd.Set(false)
								s.openDockTab(p.ID)
							},
							Build: func() {
								comp.Icon(comp.IconProps{Name: dockIcon(p), Size: t.Size.IconSM})
								comp.Text(comp.TextProps{Text: title, Style: t.Text.Label})
							},
						})
					}
				})
			})
		})
	})
}

func (s *Shell) dockFullscreenButton() {
	name := icon.Maximize2
	label := locales.WbDockFullscreen()
	if s.State.DockFullscreen {
		name = icon.Minimize2
		label = locales.WbDockExitFullscreen()
	}
	btn := comp.IconButton(comp.IconButtonProps{
		Icon: name, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: label,
	})
	btn.OnClick(func() {
		s.State.DockFullscreen = !s.State.DockFullscreen
		s.State.Refresh()
	})
}

func (s *Shell) dockLauncher(panels []slot.Contribution) {
	t := theme.T()
	if len(panels) == 0 {
		pattern.EmptyState(pattern.EmptyStateProps{Icon: icon.Component, Title: locales.WbNoPanels()})
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(t.Space.Px24)).Children(func() {
		ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(DockLauncherWidth), style.Padding(0, t.Space.Px24), style.Gap(t.Space.Px8)).Children(func() {
			for _, p := range panels {
				p := p
				title := tabLabel(p)
				row := ui.ButtonBase().Style(
					style.Height(DockLauncherRowHeight), style.Width(style.Fill), style.Radius(t.Radius.Control),
					style.Padding(0, t.Space.Px12), style.Gap(t.Space.Px12),
					style.Align(style.Center), style.Justify(style.Start),
				).Label(title)
				row.Style(
					style.Background(t.Color.Bg.Shelf),
					style.Hover(style.Background(t.Color.State.Hover)),
					style.Pressed(style.Background(t.Color.State.Hover)),
				)
				row.Children(func() {
					comp.Icon(comp.IconProps{Name: dockIcon(p), Size: t.Size.IconMD, Color: t.Color.Fg.Default})
					comp.Text(comp.TextProps{Text: title, Style: t.Text.Body, Color: t.Color.Fg.Default}).
						Style(style.FontWeight(500), style.Grow(1), style.SingleLine(true))
				})
				row.OnClick(func() {
					s.openDockTab(p.ID)
				})
			}
		})
	})
}

func (s *Shell) openDockTab(id string) {
	s.State.OpenDockTab(id)
	if s.OnDockTabOpen != nil {
		s.OnDockTabOpen(id)
	}
}

// dockIcon is the pane's icon, with the generic pane glyph as a fallback for a
// contribution that names none (a plugin, say).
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

// statusbarRegion makes the status bar again as the state changes, so the app
// can show and hide it by writing Statusbar and bumping Rev.
func (s *Shell) statusbarRegion() {
	ui.Dynamic(func() {
		s.State.Rev.Get()
		if s.State.Statusbar {
			s.themed(s.statusbar)
		}
	})
}

func (s *Shell) statusbar() {
	t := theme.T()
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
	bar := ui.Row().Style(style.Height(StatusBarHeight), style.Padding(0, 12), style.Gap(t.Space.Px12), style.Align(style.Center), style.Background(t.Color.Bg.Sunken))
	bar.Children(func() {
		leading, overflowLeading := slot.Take(slot.Cardinality{Kind: slot.Overflow, N: StatusBarOverflow}, split(contract.GroupLeading))
		for _, contrib := range leading {
			if contrib.Render != nil {
				s.Slots.RenderOne(contrib, s.currentContext())
			}
		}
		if len(overflowLeading) > 0 {
			comp.Text(comp.TextProps{Text: "+" + itoa(len(overflowLeading)), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
		ui.Row().Style(style.Grow(1))
		trailing, overflowTrailing := slot.Take(slot.Cardinality{Kind: slot.Overflow, N: StatusBarOverflow}, split(contract.GroupTrailing))
		for _, contrib := range trailing {
			if contrib.Render != nil {
				s.Slots.RenderOne(contrib, s.currentContext())
			}
		}
		if len(overflowTrailing) > 0 {
			comp.Text(comp.TextProps{Text: "+" + itoa(len(overflowTrailing)), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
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
