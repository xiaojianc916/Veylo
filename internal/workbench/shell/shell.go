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

const shellLayoutDuration = 220 * time.Millisecond

type State struct {
	SidebarOpen    bool
	SidebarWidth   *ui.Signal[float32]
	ExpandedGroups map[string]bool
	DockOpen       bool
	DockWanted     bool
	DockFullscreen bool
	DockWidth      *ui.Signal[float32]
	DockTabs       []string
	ActiveDockTab  int
	Statusbar      bool
	Rev            *ui.Signal[uint64]
}

func NewState() *State {
	s := &State{ExpandedGroups: map[string]bool{}}
	s.ensure()
	return s
}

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

func (s *State) Refresh() {
	s.ensure()
	s.Rev.Update(func(n uint64) uint64 { return n + 1 })
}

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
	Title           string
	State           *State
	Router          *route.Router
	Slots           *slot.Registry
	Resolver        *theme.Resolver
	Commands        *command.Registry
	Dispatch        *dispatch.Dispatcher
	Inputs          func() theme.Inputs
	InputsFor       func() theme.Inputs
	Context         func() slot.Context
	ChromeStart     func()
	ChromeEnd       func()
	OnDockTabOpen   func(id string)
	DockToggle      func()
	DockToggleShown func() bool
	Overlays        func()
	Palette         *icommand.State

	footerMore      *ui.Signal[bool]
	dockAdd         *ui.Signal[bool]
	dockDragging    *ui.Signal[bool]
	sidebarDragging *ui.Signal[bool]
}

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
	ui.Untrack(func() struct{} {
		s.Router.Sync()
		return struct{}{}
	})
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
			command.Palette(s.Commands, s.currentContext(), s.Palette, func(cmd command.Command) {
				if cmd.Run != nil {
					_ = cmd.Run(context.Background(), command.Args{})
				}
			})
		}
	})
}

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

func (s *Shell) gapStart() float32 {
	s.State.Rev.Get()
	if s.State.SidebarOpen {
		return 0
	}
	return OuterGap
}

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
			ui.Row().Style(style.Width(72))
			comp.Text(comp.TextProps{Text: s.Title, Style: t.Text.Label, Color: t.Color.Fg.Muted}).Style(style.Grow(1))
			ui.Row().Style(style.Width(72))
		}
		if s.ChromeEnd != nil {
			s.ChromeEnd()
		}
	})
}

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
			ui.Dynamic(func() {
				s.State.Rev.Get()
				if s.State.SidebarOpen {
					s.themed(s.sidebar)
				}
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

func (s *Shell) dockToggleControl() {
	ui.Box().Style(
		style.Position(style.Absolute),
		style.Top(OuterGap), style.Right(OuterGap+MainRadius),
		style.ZIndex(3), style.Align(style.Center), style.Justify(style.Center),
	).Children(s.DockToggle)
}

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

func layoutTransition() *ui.Transition {
	return &ui.Transition{
		Size:      true,
		Animation: ui.Animation{Duration: shellLayoutDuration, Ease: ui.CubicBezier(0.2, 0, 0, 1)},
	}
}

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

func (s *Shell) workspaceContent() {
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		s.mainCard(s.gapStart, s.dockInset)
		s.dockPane()
	})
}

func (s *Shell) dockInset() float32 {
	if s.State.DockOpen {
		return 0
	}
	return OuterGap
}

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

func (s *Shell) dockPane() {
	width := func() float32 {
		s.State.Rev.Get()
		if !s.State.DockOpen {
			return 0
		}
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

func (s *Shell) dockRegion() {
	ui.Dynamic(func() {
		s.State.Rev.Get()
		s.themed(s.dock)
	})
}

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

func (s *Shell) dockStrip(panels []slot.Contribution, byID map[string]slot.Contribution) {
	t := theme.T()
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

func dockIcon(p slot.Contribution) icon.Name {
	name := icon.Name(p.Icon)
	if icon.SVG(name) == nil {
		return icon.Component
	}
	return name
}

func tabLabel(c slot.Contribution) string {
	if c.Title != "" {
		return c.Title
	}
	if i := strings.LastIndex(c.ID, "."); i >= 0 && i+1 < len(c.ID) {
		return c.ID[i+1:]
	}
	return c.ID
}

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
