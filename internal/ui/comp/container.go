package comp

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/ui/icon"
	"poietica/internal/ui/theme"
)

// CardProps configures Card.
type CardProps struct {
	Padding float32
	// Sunken draws an inset card instead of a raised one.
	Sunken bool
	// Build fills the card.
	Build func()
	// Grow makes the card fill its parent.
	Grow bool
}

// Card is a surface grouping related content.
func Card(c *ui.Context, p CardProps) ui.Element {
	t := theme.T(c)
	pad := p.Padding
	if pad <= 0 {
		pad = t.Space.Px16
	}
	bg := t.Color.Bg.Surface
	if p.Sunken {
		bg = t.Color.Bg.Sunken
	}
	e := ui.Column(c).Padding(pad).Radius(t.Radius.Card).
		Background(bg).Border(t.Border.Default, t.Color.Border.Default)
	if p.Grow {
		e = e.Grow(1)
	}
	e.Children(func() {
		if p.Build != nil {
			p.Build()
		}
	})
	return e
}

// ScrollAreaProps configures ScrollArea.
type ScrollAreaProps struct {
	Padding float32
	// Build fills the scrolling content.
	Build func()
	// Grow makes the area fill its parent.
	Grow bool
}

// ScrollArea scrolls its content vertically, with the themed scrollbar.
func ScrollArea(c *ui.Context, p ScrollAreaProps) ui.Element {
	t := theme.T(c)
	e := ui.Scroll(c)
	if p.Grow {
		e = e.Grow(1)
	}
	if p.Padding > 0 {
		e = e.Padding(p.Padding)
	}
	e = e.ScrollbarStyle(ui.ScrollbarStyle{
		ThumbWidth: 5,
		Thumb:      t.Color.Scrollbar,
		Hover:      t.Color.Border.Strong,
		Radius:     t.Radius.Pill,
	})
	e.Children(func() {
		if p.Build != nil {
			p.Build()
		}
	})
	return e
}

// ListRowProps configures ListRow.
type ListRowProps struct {
	Title    string
	Subtitle string
	Icon     icon.Name
	Selected bool
	Disabled bool
	// Accessory builds trailing content, such as a badge or a menu button.
	Accessory func()
	// OnClick runs when the row is clicked.
	OnClick func()
}

// ListRow is one selectable row of a list or sidebar.
func ListRow(c *ui.Context, p ListRowProps) ui.Element {
	t := theme.T(c)
	e := ui.ButtonBase(c)
	if p.Disabled {
		e = e.Disabled(true)
	}
	st := StateOf(e)
	bg := ui.Color{}
	switch {
	case p.Selected:
		bg = t.Color.Accent.Subtle
	case st.Pressed:
		bg = t.Color.State.Pressed
	case st.Hovered:
		bg = t.Color.State.Hover
	}
	e = e.Padding(t.Space.Px6, t.Space.Px8).Radius(t.Space.Px6).
		Gap(t.Space.Px8).AlignItems(ui.Center).Background(bg)
	fg := t.Color.Fg.Default
	if p.Selected {
		fg = t.Color.Accent.Fg
	}
	e.Children(func() {
		if p.Icon != "" {
			Icon(c, IconProps{Name: p.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
		}
		ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
			styleText(ui.Text(c, p.Title), t.Text.Body).TextColor(fg).MaxLines(1)
			if p.Subtitle != "" {
				styleText(ui.Text(c, p.Subtitle), t.Text.Caption).
					TextColor(t.Color.Fg.Muted).MaxLines(1)
			}
		})
		if p.Accessory != nil {
			p.Accessory()
		}
	})
	if e.Clicked() && p.OnClick != nil {
		p.OnClick()
	}
	return e
}

// TabsProps configures Tabs.
type TabsProps struct {
	Selected *int
	Labels   []string
	Grow     bool
}

// Tabs is a horizontal set of exclusive views with an underline on the chosen
// one. Changing the tab writes through Selected.
func Tabs(c *ui.Context, p TabsProps) ui.Element {
	t := theme.T(c)
	row := ui.Row(c).Gap(t.Space.Px4).AlignItems(ui.End)
	if p.Grow {
		row = row.Grow(1)
	}
	row.Children(func() {
		for i, label := range p.Labels {
			index := i
			tab := ui.ButtonBase(c)
			tab.Padding(t.Space.Px8, t.Space.Px4).Gap(t.Space.Px4)
			if p.Selected != nil && *p.Selected == index {
				tab.TextColor(t.Color.Fg.Default)
			} else {
				tab.TextColor(t.Color.Fg.Muted)
			}
			if tab.Hovered() {
				tab.Background(t.Color.State.Hover)
			}
			tab.Children(func() {
				styleText(ui.Text(c, label), t.Text.BodyStrong)
				indicator := ui.Row(c).Height(t.Border.Strong * 1.5).Width(0)
				if p.Selected != nil && *p.Selected == index {
					indicator = indicator.Width(float32(len([]rune(label))) * t.Text.Body.Size * 0.5)
				}
				indicator.Background(t.Color.Accent.Solid).Radius(t.Radius.Pill)
			})
			if tab.Clicked() && p.Selected != nil {
				*p.Selected = index
			}
		}
	})
	return row
}

// CollapsibleProps configures Collapsible.
type CollapsibleProps struct {
	Open    *bool
	Title   string
	Summary string
	Build   func()
}

// Collapsible reveals its content when opened.
func Collapsible(c *ui.Context, p CollapsibleProps) ui.Element {
	t := theme.T(c)
	label := p.Title
	if p.Summary != "" {
		label = p.Title + " · " + p.Summary
	}
	e := ui.Collapsible(c, label, p.Open, func() {
		if p.Build != nil {
			p.Build()
		}
	})
	return e.FontSize(t.Text.Body.Size).TextColor(t.Color.Fg.Default)
}
