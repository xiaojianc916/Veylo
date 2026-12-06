// Package dock is the conversation card's right-hand auxiliary panel: the
// floating card beside the conversation, its tab strip, its launcher and the
// panels it shows.
//
// It is a pure view. The app owns the state (which panels exist, which tab is
// active, whether the panel is full screen) and passes the panels in, so the
// dock never learns what a file tree or a terminal is.
//
// The metrics come from the old Poietica shell: one 8 DIP gap and a 16 DIP
// corner around both cards, a 40 DIP tab strip whose tabs are 24 to 44 wide
// characters plus an icon, and a launcher column capped at 320 DIP.
package dock

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/locales"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/pattern"
	"poietica/internal/ui/theme"
)

// The dock's product geometry. It is layout, not visual tokens: the tab strip
// and the launcher pick their own density, so the numbers live here.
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
	// LauncherRow is one launcher entry: the old dock's 52 DIP row.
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
	Build func(c *ui.Context)
	// Offer hides the panel from the launcher and the new-tab menu when
	// false: a panel that only code opens.
	Offer bool
}

// State is the dock's view state. The app owns it.
type State struct {
	// Open is whether the dock card shows at all.
	Open bool
	// Fullscreen widens the card over the conversation card.
	Fullscreen bool
	// Active is the panel drawn in the body; "" shows the launcher.
	Active Kind
	// Tabs are the panels opened so far, in strip order.
	Tabs []Kind
	// MenuOpen is the new-tab menu's state.
	MenuOpen bool

	// OnOpen opens a panel as a tab (from the launcher or the menu).
	OnOpen func(kind Kind)
	// OnSelect focuses a tab, OnCloseTab closes one.
	OnSelect func(kind Kind)
	OnClose  func(kind Kind)
	// OnToggleFullscreen and OnClosePanel drive the strip's end buttons; a
	// nil OnClosePanel drops the close control.
	OnToggleFullscreen func()
	OnClosePanel       func()
}

// Model holds the dock state and the panels it draws.
type Model struct {
	State  *State
	Panels []Panel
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

// View draws the dock card: the strip and the active body, or the launcher
// when nothing is open yet.
func (m *Model) View(c *ui.Context) {
	if m.State == nil {
		return
	}
	s := m.State
	t := theme.T(c)
	ui.Column(c).Fill().Background(t.Color.Bg.Canvas).Children(func() {
		if len(s.Tabs) == 0 || s.Active == "" {
			m.launcher(c)
			return
		}
		m.strip(c)
		body := ui.Box(c).Grow(1).Clip()
		body.Children(func() {
			if active, ok := m.panel(s.Active); ok && active.Build != nil {
				active.Build(c)
				return
			}
			m.empty(c)
		})
	})
}

// strip draws the tab row: the open tabs at the start, the new-tab and the
// full-screen controls at the end. Full screen drops the outer close control,
// because the card is the only thing on the window then.
func (m *Model) strip(c *ui.Context) {
	s := m.State
	t := theme.T(c)
	left := Radius - 4
	right := Radius
	if !s.Fullscreen {
		right = Radius + Control + 4
	}
	row := ui.Row(c).Height(TabStripHeight).FillWidth().
		Padding(0, right, 0, left).Gap(t.Space.Px4).AlignItems(ui.Center).
		Border(1, t.Color.Border.Subtle)
	row.Children(func() {
		tabs := ui.Row(c).Grow(1).Gap(t.Space.Px4).AlignItems(ui.Center).ClipX()
		tabs.Children(func() {
			for _, kind := range s.Tabs {
				panel, ok := m.panel(kind)
				if !ok {
					continue
				}
				m.tab(c, panel)
			}
		})
		ui.Spacer(c)
		m.iconControl(c, icon.Plus, locales.ConvDockNewTab(), s.MenuOpen, func() {
			s.MenuOpen = !s.MenuOpen
		})
		full := s.Fullscreen
		name := locales.ConvDockFullscreen()
		if full {
			name = locales.ConvDockExitFullscreen()
		}
		glyph := icon.Maximize2
		if full {
			glyph = icon.Minimize2
		}
		m.iconControl(c, glyph, name, false, func() {
			if s.OnToggleFullscreen != nil {
				s.OnToggleFullscreen()
			}
		})
		if s.OnClosePanel != nil {
			m.iconControl(c, icon.Close, locales.WbCloseDock(), false, s.OnClosePanel)
		}
	})
	m.newTabMenu(c)
}

// newTabMenu floats the offered panels above the strip.
func (m *Model) newTabMenu(c *ui.Context) {
	s := m.State
	if !s.MenuOpen {
		return
	}
	t := theme.T(c)
	anchor := ui.Box(c).Width(0).Height(0)
	anchor.Children(func() {
		btn := ui.ButtonBase(c).Size(Control, Control)
		btn.OnClick(func() { s.MenuOpen = false })
	})
	ui.PopoverBase(c, anchor, &s.MenuOpen, func(panel ui.Element) {
		panel = comp.MenuPanel(c, panel, 180)
		panel.Children(func() {
			for _, offer := range m.Offered() {
				offer := offer
				row := ui.ButtonBase(c).Label(offer.Title)
				clicked := comp.MenuRow(c, row, comp.MenuRowProps{Build: func() {
					comp.Icon(c, comp.IconProps{Name: offer.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
					comp.Text(c, comp.TextProps{Text: offer.Title, Style: t.Text.Body, Color: t.Color.Fg.Default}).Grow(1)
				}})
				if clicked {
					s.MenuOpen = false
					if s.OnOpen != nil {
						s.OnOpen(offer.Kind)
					}
				}
			}
		})
	})
}

// tab draws one tab: its glyph over a close cross, then the title. The
// selected tab takes a solid face; the others only take it under the pointer,
// which is the old dock's one rule.
func (m *Model) tab(c *ui.Context, panel Panel) {
	s := m.State
	t := theme.T(c)
	active := s.Active == panel.Kind
	button := ui.ButtonBase(c).Height(TabHeight).MaxWidth(TabMaxWidth).
		Radius(t.Space.Px4).Padding(0, t.Space.Px6).
		Gap(t.Space.Px2).AlignItems(ui.Center).Label(panel.Title)
	// The chosen tab takes the selected-inactive face, not the raised surface:
	// on the card those two are the same color in the light set, and a tab
	// that cannot be told from the strip behind it is not a tab.
	if active {
		button.Background(t.Color.State.SelectedInactive)
	} else if button.Hovered() {
		button.Background(t.Color.State.Hover)
	}
	closing := false
	button.Children(func() {
		// The cross takes the glyph's own cell while the pointer is on the
		// tab, so an idle strip is icons and titles only and a hovered one
		// says how to close it.
		if s.OnClose != nil && button.Hovered() {
			close := ui.ButtonBase(c).Size(IconSize+2, IconSize+2).Radius(t.Space.Px2).
				Center().Label(locales.WbCloseDock())
			close.Children(func() {
				comp.Icon(c, comp.IconProps{Name: icon.X, Size: IconSize - 2, Color: t.Color.Fg.Muted})
			})
			if close.Clicked() {
				closing = true
			}
		} else {
			comp.Icon(c, comp.IconProps{Name: panel.Icon, Size: IconSize, Color: t.Color.Fg.Muted})
		}
		ui.Text(c, panel.Title).FontSize(12).TextColor(t.Color.Fg.Default).MaxLines(1)
	})
	if closing {
		if s.OnClose != nil {
			s.OnClose(panel.Kind)
		}
		return
	}
	if button.Clicked() && s.OnSelect != nil {
		s.OnSelect(panel.Kind)
	}
}

// iconControl is one 24 DIP square control of the strip.
func (m *Model) iconControl(c *ui.Context, name icon.Name, label string, active bool, onClick func()) {
	t := theme.T(c)
	b := ui.ButtonBase(c).Size(Control, Control).Radius(t.Space.Px6).Center().Label(label)
	ink := t.Color.Fg.Muted
	switch {
	case active:
		b.Background(t.Color.State.SelectedInactive)
		ink = t.Color.Fg.Default
	case b.Hovered():
		b.Background(t.Color.State.Hover)
		ink = t.Color.Fg.Default
	}
	b.Children(func() {
		comp.Icon(c, comp.IconProps{Name: name, Size: t.Size.IconMD, Color: ink})
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
}

// launcher draws the column the old dock showed before anything was open:
// one 52 DIP row per panel, its glyph beside the name. Every row keeps the
// soft face — that is what makes the column read as a list of choices rather
// than as loose text — and the row under the pointer takes the stronger one,
// which is the old dock's only interaction.
func (m *Model) launcher(c *ui.Context) {
	s := m.State
	t := theme.T(c)
	offers := m.Offered()
	if len(offers) == 0 {
		m.empty(c)
		return
	}
	wrapper := ui.Column(c).Fill().Justify(ui.Center)
	wrapper.Children(func() {
		column := ui.Column(c).FillWidth().MaxWidth(LauncherWidth).Margin(0, ui.Auto).
			Padding(0, t.Space.Px16).Gap(t.Space.Px8)
		column.Children(func() {
			for _, offer := range offers {
				offer := offer
				row := ui.ButtonBase(c).Height(LauncherRow).FillWidth().
					Radius(t.Space.Px8).Padding(0, t.Space.Px12).
					Gap(t.Space.Px12).AlignItems(ui.Center).Justify(ui.Start).Label(offer.Title)
				if row.Hovered() || row.Pressed() {
					row.Background(t.Color.State.SelectedInactive)
				} else {
					row.Background(t.Color.Bg.Sunken)
				}
				row.Children(func() {
					ink := t.Color.Fg.Muted
					if row.Hovered() {
						ink = t.Color.Fg.Default
					}
					comp.Icon(c, comp.IconProps{Name: offer.Icon, Size: t.Size.IconMD, Color: ink})
					ui.Text(c, offer.Title).FontSize(14).TextColor(t.Color.Fg.Default).MaxLines(1)
					ui.Spacer(c)
				})
				if row.Clicked() && s.OnOpen != nil {
					s.OnOpen(offer.Kind)
				}
			}
		})
	})
}

// empty is the "nothing open" state inside the card.
func (m *Model) empty(c *ui.Context) {
	pattern.EmptyState(c, pattern.EmptyStateProps{
		Icon:        icon.PanelRight,
		Title:       locales.ConvDockNoPanel(),
		Description: locales.ConvDockNoPanelDetail(),
	})
}
