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

const (
	Gap            float32 = 8
	Radius         float32 = 16
	Control        float32 = 24
	TabStripHeight float32 = 40
	TabMinWidth    float32 = 96
	TabMaxWidth    float32 = 176
	TabHeight      float32 = 24
	IconSize       float32 = 14
	LauncherWidth  float32 = 320
	LauncherRow    float32 = 52
)

type Kind string

const (
	KindSideChat Kind = "aux.chat"
	KindFiles    Kind = "aux.files"
	KindReview   Kind = "aux.review"
	KindTerminal Kind = "aux.terminal"
	KindBrowser  Kind = "aux.browser"
)

type Panel struct {
	Kind  Kind
	Title string
	Icon  icon.Name
	Build func()
	Offer bool
}

type State struct {
	Open       bool
	Fullscreen *ui.Signal[bool]
	Active     *ui.Signal[Kind]
	Tabs       *ui.Signal[[]Kind]
	MenuOpen   *ui.Signal[bool]

	OnOpen             func(kind Kind)
	OnSelect           func(kind Kind)
	OnClose            func(kind Kind)
	OnToggleFullscreen func()
	OnClosePanel       func()
}

func NewState() *State {
	s := &State{}
	s.ensure()
	return s
}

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

	theme *theme.Resolved
}

func NewModel(panels []Panel) *Model {
	return &Model{State: NewState(), Panels: panels}
}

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

func (m *Model) themed(fn func()) {
	if m.theme != nil {
		theme.PushScope(m.theme)
		defer theme.PopScope()
	}
	fn()
}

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

func (m *Model) strip() {
	s := m.State
	t := theme.T()
	left := Radius - 4
	row := ui.Row().Style(
		style.Height(TabStripHeight), style.Width(style.Fill),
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

func (m *Model) tab(panel Panel) {
	s := m.State
	t := theme.T()
	active := func() bool { return s.Active.Get() == panel.Kind }
	button := ui.ButtonBase().Style(
		style.Height(TabHeight), style.MaxWidth(TabMaxWidth), style.Radius(t.Space.Px4),
		style.Padding(0, t.Space.Px6), style.Gap(t.Space.Px2), style.Align(style.Center),
		style.Hover(style.Background(t.Color.State.Hover)),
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
