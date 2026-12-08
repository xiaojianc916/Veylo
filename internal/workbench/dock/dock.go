// Package dock is the conversation card's right-hand auxiliary panel: the
// floating card beside the conversation, its tab strip, its launcher and the
// panels it shows.
//
// It is a pure view. The app owns the state (which panels exist, which tab is
// active, whether the panel is full screen) and passes the panels in, so the
// dock never learns what a file tree or a terminal is.
package dock

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// The dock's product geometry, not visual tokens: the tab strip and the
// launcher pick their own density, so the numbers live here.
const (
	// Gap separates the dock card from the conversation card and the window.
	Gap float32 = 8
	// Radius rounds the dock card, as it rounds the conversation card.
	Radius float32 = 16
	// Control is the corner control (the toggle, the tab strip's end buttons).
	Control float32 = 24
	// TabStripHeight is the strip above the panel body.
	TabStripHeight float32 = 40
	// TabMinWidth and TabMaxWidth bound one tab.
	TabMinWidth float32 = 96
	TabMaxWidth float32 = 176
	// TabHeight is one tab's height; its inner glyph is IconSize.
	TabHeight float32 = 24
	IconSize  float32 = 14
	// LauncherWidth caps the launcher column.
	LauncherWidth float32 = 320
	// LauncherRow is one launcher entry.
	LauncherRow float32 = 52
)

// Kind names a built-in panel. The app maps each kind onto its own view.
type Kind string

const (
	KindSideChat Kind = "aux.chat"
	KindFiles    Kind = "aux.files"
	KindReview   Kind = "aux.review"
	KindTerminal Kind = "aux.terminal"
	KindBrowser  Kind = "aux.browser"
)

// Panel is one panel the dock can show.
type Panel struct {
	Kind Kind
	// Title is the tab label; Icon is its leading glyph.
	Title string
	Icon  icon.Name
	// Build fills the panel body.
	Build func()
	// Offer hides the panel from the launcher and the new-tab menu when
	// false: a panel that only code opens.
	Offer bool
}

// State is the dock's view state. The app owns it and makes it with NewState.
//
// The fields the view reads as they change are signals: the view runs once per
// mount, so a tab switched or a menu opened updates only what follows the
// signal.
type State struct {
	// Open is whether the dock card shows at all.
	Open bool
	// Fullscreen widens the card over the conversation card.
	Fullscreen *ui.Signal[bool]
	// Active is the panel drawn in the body; "" shows the launcher.
	Active *ui.Signal[Kind]
	// Tabs are the panels opened so far, in strip order.
	Tabs     *ui.Signal[[]Kind]
	MenuOpen *ui.Signal[bool]

	// OnOpen opens a panel as a tab (from the launcher or the menu).
	OnOpen func(kind Kind)
	// OnSelect focuses a tab, OnClose closes one.
	OnSelect func(kind Kind)
	OnClose  func(kind Kind)
	// OnToggleFullscreen and OnClosePanel drive the strip's end buttons; a
	// nil OnClosePanel drops the close control.
	OnToggleFullscreen func()
	OnClosePanel       func()
}

// NewState returns the dock state with its signals made.
func NewState() *State {
	s := &State{}
	s.ensure()
	return s
}

// ensure makes the signals of a state built as a literal, so a zero State
// still draws.
func (s *State) ensure() {
	if s.Fullscreen == nil {
		s.Fullscreen = ui.NewSignal(false)
	}
	if s.Active == nil {
		s.Active = ui.NewSignal[Kind]("")
	}
	if s.Tabs == nil {
		s.Tabs = ui.NewSignalFunc[[]Kind](nil, nil)
	}
	if s.MenuOpen == nil {
		s.MenuOpen = ui.NewSignal(false)
	}
}

type Model struct {
	State  *State
	Panels []Panel

	// theme is the resolved theme the view was built under, re-entered for
	// the branches mygo makes after the first build.
	theme *theme.Resolved
}

// NewModel returns a dock drawing panels, with the state signals made.
func NewModel(panels []Panel) *Model {
	return &Model{State: NewState(), Panels: panels}
}

// Offered returns the panels the launcher and the menu may show.
func (m *Model) Offered() []Panel {
	out := make([]Panel, 0, len(m.Panels))
	for _, p := range m.Panels {
		if p.Offer {
			out = append(out, p)
		}
	}
	return out
}

func (m *Model) panel(kind Kind) (Panel, bool) {
	for _, p := range m.Panels {
		if p.Kind == kind {
			return p, true
		}
	}
	return Panel{}, false
}

// themed runs fn under the theme the view was built with. mygo makes the
// branches of Show, the rows of For and popup panes after the view's first
// run, when the caller's token scope is no longer on the stack.
func (m *Model) themed(fn func()) {
	if m.theme != nil {
		theme.PushScope(m.theme)
		defer theme.PopScope()
	}
	fn()
}

// View draws the dock card: the strip and the active body, or the launcher
// when nothing is open yet.
func (m *Model) View() {
	if m.State == nil {
		return
	}
	m.State.ensure()
	m.theme = theme.Current()
	s := m.State
	t := theme.T()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(t.Color.Bg.Canvas)).Children(func() {
		ui.Show(func() bool {
			return len(s.Tabs.Get()) == 0 || s.Active.Get() == ""
		}, func() {
			m.themed(m.launcher)
		}, func() {
			m.themed(func() {
				m.strip()
				body := ui.Box().Style(style.Grow(1), style.Overflow(style.Clip))
				body.Children(func() {
					ui.Dynamic(func() {
						m.themed(func() {
							if active, ok := m.panel(s.Active.Get()); ok && active.Build != nil {
								active.Build()
								return
							}
							m.empty()
						})
					})
				})
			})
		})
	})
}

// strip draws the tab row: the open tabs, then the add and full-screen
// controls. Full screen drops the close control because the card is the only
// thing on the window then.
func (m *Model) strip() {
	s := m.State
	t := theme.T()
	left := Radius - 4
	row := ui.Row().Style(
		style.Height(TabStripHeight), style.Width(style.Fill),
		// The strip keeps room for the close control unless the card fills the
		// window.
		style.Padding(func() style.Edges {
			right := float32(Radius)
			if !s.Fullscreen.Get() {
				right = Radius + Control + 4
			}
			return style.Pad(0, right, 0, left)
		}),
		style.Gap(t.Space.Px4), style.Align(style.Center),
		style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Subtle),
	)
	row.Children(func() {
		tabs := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1))
		tabs.Children(func() {
			ui.Row().Style(style.Gap(t.Space.Px4), style.Align(style.Center)).Children(func() {
				ui.For(s.Tabs, func(kind Kind) Kind { return kind }, func(kind Kind) {
					m.themed(func() {
						if panel, ok := m.panel(kind); ok {
							m.tab(panel)
						}
					})
				})
			})
		})
		ui.Spacer()
		add := m.iconControl(icon.Plus, locales.WbDockNewTab(), s.MenuOpen, func() {
			s.MenuOpen.Set(!s.MenuOpen.Peek())
		})
		m.themed(func() { m.newTabMenu(add) })
		full := s.Fullscreen
		ui.Show(full, func() {
			m.themed(func() {
				m.iconControl(icon.Minimize2, locales.WbDockExitFullscreen(), nil, func() {
					if s.OnToggleFullscreen != nil {
						s.OnToggleFullscreen()
					}
				})
			})
		}, func() {
			m.themed(func() {
				m.iconControl(icon.Maximize2, locales.WbDockFullscreen(), nil, func() {
					if s.OnToggleFullscreen != nil {
						s.OnToggleFullscreen()
					}
				})
			})
		})
		if s.OnClosePanel != nil {
			m.iconControl(icon.Close, locales.WbCloseDock(), nil, s.OnClosePanel)
		}
	})
}

// newTabMenu floats the offered panels below the strip's add control.
func (m *Model) newTabMenu(anchor ui.Element) {
	s := m.State
	t := theme.T()
	ui.PopoverBase(anchor, s.MenuOpen, func(panel ui.Element) {
		m.themed(func() {
			panel = comp.MenuPanel(panel, 180)
			panel.Children(func() {
				ui.For(m.Offered(), func(p Panel) Kind { return p.Kind }, func(offer Panel) {
					m.themed(func() {
						row := ui.ButtonBase().Label(offer.Title)
						comp.MenuRow(row, comp.MenuRowProps{
							OnClick: func() {
								s.MenuOpen.Set(false)
								if s.OnOpen != nil {
									s.OnOpen(offer.Kind)
								}
							},
							Build: func() {
								comp.Icon(comp.IconProps{Name: offer.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
								comp.Text(comp.TextProps{Text: offer.Title, Style: t.Text.Body, Color: t.Color.Fg.Default}).Style(style.Grow(1))
							},
						})
					})
				})
			})
		})
	})
}

// tab draws one tab: its glyph over a close cross, then the title.
func (m *Model) tab(panel Panel) {
	s := m.State
	t := theme.T()
	active := func() bool { return s.Active.Get() == panel.Kind }
	button := ui.ButtonBase().Style(
		style.Height(TabHeight), style.MaxWidth(TabMaxWidth), style.Radius(t.Space.Px4),
		style.Padding(0, t.Space.Px6), style.Gap(t.Space.Px2), style.Align(style.Center),
		style.Hover(style.Background(t.Color.State.Hover)),
		// The chosen tab takes the selected-inactive face, not the raised
		// surface: in the light set those two are the same color as the card,
		// and a tab that cannot be told from the strip behind it is not a tab.
		// It keeps that face under the pointer too.
		style.When(active,
			style.Background(t.Color.State.SelectedInactive),
			style.Hover(style.Background(t.Color.State.SelectedInactive)),
		),
	).Label(panel.Title)
	hovered := ui.NewSignal(false)
	button.OnHover(func(in bool) { hovered.Set(in) })
	button.OnClick(func() {
		if s.OnSelect != nil {
			s.OnSelect(panel.Kind)
		}
	})
	button.Children(func() {
		// The cross replaces the glyph under the pointer: an idle strip is
		// icons and titles only.
		ui.Show(func() bool { return s.OnClose != nil && hovered.Get() }, func() {
			close := ui.ButtonBase().Style(
				style.Width(IconSize+2), style.Height(IconSize+2), style.Radius(t.Space.Px2),
				style.Align(style.Center), style.Justify(style.Center),
			).Label(locales.WbCloseDock())
			close.Children(func() {
				comp.Icon(comp.IconProps{Name: icon.X, Size: IconSize - 2, Color: t.Color.Fg.Muted})
			})
			close.OnClick(func() {
				if s.OnClose != nil {
					s.OnClose(panel.Kind)
				}
			})
		}, func() {
			comp.Icon(comp.IconProps{Name: panel.Icon, Size: IconSize}).
				Style(style.When(active, style.TextColor(t.Color.Fg.Default)))
		})
		ui.Text(panel.Title).Style(
			style.FontSize(12), style.MaxLines(1),
			style.TextColor(t.Color.Fg.Muted),
			style.When(active, style.TextColor(t.Color.Fg.Default)),
		)
	})
}

// iconControl draws a square control of the strip. active, when non-nil, marks
// it as the open one, as the add control is while its menu shows.
func (m *Model) iconControl(name icon.Name, label string, active *ui.Signal[bool], onClick func()) ui.Element {
	t := theme.T()
	attrs := []style.Attr{
		style.Width(Control), style.Height(Control), style.Radius(t.Space.Px6),
		style.Align(style.Center), style.Justify(style.Center),
		style.Hover(style.Background(t.Color.State.Hover)),
	}
	if active != nil {
		attrs = append(attrs, style.When(active,
			style.Background(t.Color.State.SelectedInactive),
			style.Hover(style.Background(t.Color.State.SelectedInactive)),
		))
	}
	b := ui.ButtonBase().Style(attrs...).Label(label)
	b.Children(func() {
		glyph := comp.Icon(comp.IconProps{Name: name, Size: t.Size.IconMD})
		if active != nil {
			glyph.Style(style.When(active, style.TextColor(t.Color.Fg.Default)))
		}
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// launcher lists the offered panels, one row per panel. Every row keeps the
// soft face so the column reads as a list of choices rather than loose text;
// the row under the pointer takes the stronger one.
func (m *Model) launcher() {
	s := m.State
	t := theme.T()
	offers := m.Offered()
	if len(offers) == 0 {
		m.empty()
		return
	}
	wrapper := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.Center))
	wrapper.Children(func() {
		column := ui.Column().Style(
			style.Width(style.Fill), style.MaxWidth(LauncherWidth), style.Margin(0, style.AutoMargin),
			style.Padding(0, t.Space.Px16), style.Gap(t.Space.Px8),
		)
		column.Children(func() {
			ui.For(offers, func(p Panel) Kind { return p.Kind }, func(offer Panel) {
				m.themed(func() {
					hovered := ui.NewSignal(false)
					row := ui.ButtonBase().Style(
						style.Height(LauncherRow), style.Width(style.Fill), style.Radius(t.Space.Px8),
						style.Padding(0, t.Space.Px12), style.Gap(t.Space.Px12),
						style.Align(style.Center), style.Justify(style.Start),
						style.Background(t.Color.Bg.Sunken),
						style.Hover(style.Background(t.Color.State.SelectedInactive)),
						style.Pressed(style.Background(t.Color.State.SelectedInactive)),
					).Label(offer.Title)
					row.OnHover(func(in bool) { hovered.Set(in) })
					row.Children(func() {
						comp.Icon(comp.IconProps{Name: offer.Icon, Size: t.Size.IconMD}).
							Style(style.When(hovered, style.TextColor(t.Color.Fg.Default)))
						ui.Text(offer.Title).Style(style.FontSize(14), style.TextColor(t.Color.Fg.Default), style.MaxLines(1))
						ui.Spacer()
					})
					row.OnClick(func() {
						if s.OnOpen != nil {
							s.OnOpen(offer.Kind)
						}
					})
				})
			})
		})
	})
}

func (m *Model) empty() {
	pattern.EmptyState(pattern.EmptyStateProps{
		Icon:        icon.PanelRight,
		Title:       locales.WbDockNoPanel(),
		Description: locales.WbDockNoPanelDetail(),
	})
}
