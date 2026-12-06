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

	// The panel and its rows are the shared dropdown look: a neutral hover face,
	// no accent fill on the chosen row, and the check trailing it.
	sel.Popup(func(panel ui.Element) {
		panel = MenuPanel(c, panel, 0)
		panel.Children(func() {
			rows := MenuRowList(c)
			rows.Children(func() {
				for _, o := range p.Options {
					option := o
					chosen := p.Selected != nil && option.Value == *p.Selected
					row := sel.Item(option.Value)
					MenuRow(c, row, MenuRowProps{Chosen: chosen, Disabled: option.Disabled, Build: func() {
						if option.Icon != "" {
							Icon(c, IconProps{Name: option.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
						}
						styleText(ui.Text(c, option.Label), t.Text.Body).Grow(1)
						if chosen {
							Icon(c, IconProps{Name: icon.Check, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
						}
					}})
				}
			})
		})
	})
	return sel.Trigger
}
