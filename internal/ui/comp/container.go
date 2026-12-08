package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type CardProps struct {
	Padding float32
	// Sunken draws an inset card instead of a raised one.
	Sunken bool
	Build  func()
	Grow   bool
}

func Card(p CardProps) ui.Element {
	t := theme.T()
	pad := p.Padding
	if pad <= 0 {
		pad = t.Space.Px16
	}
	bg := t.Color.Bg.Surface
	if p.Sunken {
		bg = t.Color.Bg.Sunken
	}
	e := ui.Column().Style(s.Padding(pad), s.Radius(t.Radius.Card), s.Background(bg), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default))
	if p.Grow {
		e = e.Style(s.Grow(1))
	}
	e.Children(func() {
		if p.Build != nil {
			p.Build()
		}
	})
	return e
}

type ScrollAreaProps struct {
	Padding float32
	Build   func()
	Grow    bool
	// Track, when non-nil, is the scroll position the caller owns.
	Track *ui.ScrollState
}

func ScrollArea(p ScrollAreaProps) ui.Element {
	t := theme.T()
	e := ui.ScrollView()
	if p.Grow {
		e = e.Style(s.Grow(1))
	}
	if p.Padding > 0 {
		e = e.Style(s.Padding(p.Padding))
	}
	if p.Track != nil {
		e = e.TrackScroll(p.Track)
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

type ListRowProps struct {
	Title    string
	Subtitle string
	Icon     icon.Name
	Selected bool
	Disabled bool
	OnClick  func()
	// Accessory builds trailing content, such as a badge or a menu button.
	Accessory func()
}

func ListRow(p ListRowProps) ui.Element {
	t := theme.T()
	bg := s.Color{}
	if p.Selected {
		bg = t.Color.Accent.Subtle
	}
	e := ui.ButtonBase().Style(
		s.Padding(t.Space.Px6, t.Space.Px8), s.Radius(t.Space.Px6),
		s.Gap(t.Space.Px8), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.Pressed(s.Background(t.Color.State.Pressed)),
		s.FocusVisible(s.Background(t.Color.State.SelectedInactive)),
	)
	if p.Selected {
		e = e.Style(s.Background(bg))
	}
	if p.Disabled {
		e = e.Disabled(true)
	}
	fg := t.Color.Fg.Default
	if p.Selected {
		fg = t.Color.Accent.Fg
	}
	if p.OnClick != nil && !p.Disabled {
		e = e.OnClick(p.OnClick)
	}
	e.Children(func() {
		if p.Icon != "" {
			Icon(IconProps{Name: p.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
		}
		ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px2)).Children(func() {
			styleText(ui.Text(p.Title), t.Text.Body).Style(s.TextColor(fg), s.MaxLines(1))
			if p.Subtitle != "" {
				styleText(ui.Text(p.Subtitle), t.Text.Caption).
					Style(s.TextColor(t.Color.Fg.Muted), s.MaxLines(1))
			}
		})
		if p.Accessory != nil {
			p.Accessory()
		}
	})
	return e
}

type TabsProps struct {
	Selected *ui.Signal[int]
	Labels   []string
	Grow     bool
}

// Tabs is a horizontal set of exclusive views; changing the tab writes
// through Selected.
func Tabs(p TabsProps) ui.Element {
	t := theme.T()
	row := ui.Row().Style(s.Gap(t.Space.Px4), s.Align(s.End))
	if p.Grow {
		row = row.Style(s.Grow(1))
	}
	row.Children(func() {
		for i, label := range p.Labels {
			index := i
			selected := func() bool { return p.Selected != nil && p.Selected.Get() == index }
			tab := ui.ButtonBase().Style(
				s.Padding(t.Space.Px8, t.Space.Px4), s.Gap(t.Space.Px4),
				s.TextColor(t.Color.Fg.Muted),
				s.When(selected, s.TextColor(t.Color.Fg.Default)),
				s.Hover(s.Background(t.Color.State.Hover)),
				s.FocusVisible(s.Background(t.Color.State.SelectedInactive)),
			)
			tab.OnClick(func() {
				if p.Selected != nil {
					p.Selected.Set(index)
				}
			})
			tab.Children(func() {
				styleText(ui.Text(label), t.Text.BodyStrong)
				indicator := ui.Row().Style(s.Height(t.Border.Strong*1.5), s.Width(0),
					s.When(selected, s.Width(float32(len([]rune(label)))*t.Text.Body.Size*0.5)),
					s.Background(t.Color.Accent.Solid), s.Radius(t.Radius.Pill),
				)
				_ = indicator
			})
		}
	})
	return row
}

type CollapsibleProps struct {
	Open    *ui.Signal[bool]
	Title   string
	Summary string
	Build   func()
}

func Collapsible(p CollapsibleProps) ui.Element {
	t := theme.T()
	label := p.Title
	if p.Summary != "" {
		label = p.Title + " · " + p.Summary
	}
	e := ui.Collapsible(label, p.Open, func() {
		if p.Build != nil {
			p.Build()
		}
	})
	return e.Style(s.FontSize(t.Text.Body.Size), s.TextColor(t.Color.Fg.Default))
}
