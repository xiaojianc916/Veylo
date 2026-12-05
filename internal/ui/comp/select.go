package comp

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/ui/icon"
	"poietica/internal/ui/theme"
)

// Option is one choice in a select.
type Option[T comparable] struct {
	Value    T
	Label    string
	Icon     icon.Name
	Disabled bool
}

// SelectProps configures Select. The zero value selects nothing.
type SelectProps[T comparable] struct {
	Selected    *T
	Options     []Option[T]
	Placeholder string
	Disabled    bool
	A11yName    string
}

// Select is a dropdown choosing one value. The trigger looks like an input;
// the popup looks like a menu.
func Select[T comparable](c *ui.Context, p SelectProps[T]) ui.Element {
	t := theme.T(c)
	sel := ui.SelectBase(c, p.Selected)
	if p.Disabled {
		sel.Trigger.Disabled(true)
	}
	st := StateOf(sel.Trigger)
	border := t.Color.Border.Default
	if st.Focused {
		border = t.Color.Border.Focus
	} else if st.Hovered {
		border = t.Color.Border.Strong
	}
	sel.Trigger.Height(heightForSize(t, t.Size.ControlMD, t.Text.Body)).
		Padding(0, t.Space.Px12).Radius(t.Radius.Control).
		Background(t.Color.Bg.Surface).Border(t.Border.Default, border).
		Gap(t.Space.Px8).AlignItems(ui.Center)
	sel.Trigger.Children(func() {
		label := p.Placeholder
		color := t.Color.Fg.Disabled
		selectedIcon := icon.Name("")
		for _, o := range p.Options {
			if p.Selected != nil && o.Value == *p.Selected {
				label = o.Label
				color = t.Color.Fg.Default
				selectedIcon = o.Icon
				break
			}
		}
		if selectedIcon != "" {
			Icon(c, IconProps{Name: selectedIcon, Size: t.Size.IconSM})
		}
		styleText(ui.Text(c, label), t.Text.Body).Grow(1).TextColor(color)
		Icon(c, IconProps{Name: icon.Chevron, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
	})
	if p.A11yName != "" {
		sel.Trigger.Label(p.A11yName)
	}

	sel.Popup(func(panel ui.Element) {
		panel.Padding(t.Space.Px4).Radius(t.Radius.Card).
			Background(t.Color.Bg.Raised).Border(t.Border.Default, t.Color.Border.Default)
		panel = elevation(panel, t.Elevation.Overlay)
		panel.Children(func() {
			for _, o := range p.Options {
				item := sel.Item(o.Value)
				item.Padding(t.Space.Px6, t.Space.Px8).Radius(t.Space.Px6).
					Gap(t.Space.Px8).AlignItems(ui.Center)
				if o.Disabled {
					item.Disabled(true)
				}
				chosen := p.Selected != nil && o.Value == *p.Selected
				switch {
				case item.Highlighted():
					item.Background(t.Color.Accent.Solid).TextColor(t.Color.Accent.OnSolid)
				case chosen:
					item.Background(t.Color.Accent.Subtle).TextColor(t.Color.Accent.Fg)
				default:
					item.TextColor(t.Color.Fg.Default)
				}
				item.Children(func() {
					if o.Icon != "" {
						Icon(c, IconProps{Name: o.Icon, Size: t.Size.IconSM})
					}
					styleText(ui.Text(c, o.Label), t.Text.Body)
					if chosen {
						ui.Row(c).Grow(1)
						Icon(c, IconProps{Name: icon.Check, Size: t.Size.IconSM})
					}
				})
			}
		})
	})
	return sel.Trigger
}
