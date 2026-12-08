package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type Option[T comparable] struct {
	Value    T
	Label    string
	Icon     icon.Name
	Disabled bool
}

// SelectProps configures Select. The zero value selects nothing.
type SelectProps[T comparable] struct {
	Selected    *ui.Signal[T]
	Options     []Option[T]
	Placeholder string
	Disabled    bool
	A11yName    string
}

// Select is a dropdown choosing one value. The trigger looks like an input;
// the popup looks like a menu.
func Select[T comparable](p SelectProps[T]) ui.Element {
	t := theme.T()
	if p.Selected == nil {
		var zero T
		p.Selected = ui.NewSignal(zero)
	}
	sel := ui.SelectBase(p.Selected)
	trigger := sel.Trigger.Style(
		s.MinWidth(InputWidth),
		s.Height(heightForSize(t, t.Size.ControlMD, t.Text.Body)),
		s.Padding(0, t.Space.Px12), s.Radius(t.Radius.Control),
		s.Background(t.Color.Bg.Surface),
		s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default),
		s.Gap(t.Space.Px8), s.Align(s.Center),
		s.Hover(s.BorderColor(t.Color.Border.Strong)),
		s.FocusVisible(s.BorderColor(t.Color.Border.Focus)),
	)
	if p.Disabled {
		trigger = trigger.Disabled(true)
	}
	if p.A11yName != "" {
		trigger = trigger.Label(p.A11yName)
	}
	trigger.Children(func() {
		ui.Dynamic(func() {
			selected := p.Selected.Get()
			label := p.Placeholder
			color := t.Color.Fg.Disabled
			selectedIcon := icon.Name("")
			for _, o := range p.Options {
				if o.Value == selected {
					label = o.Label
					color = t.Color.Fg.Default
					selectedIcon = o.Icon
					break
				}
			}
			if selectedIcon != "" {
				Icon(IconProps{Name: selectedIcon, Size: t.Size.IconSM})
			}
			styleText(ui.Text(label), t.Text.Body).Style(s.Grow(1), s.TextColor(color))
			Icon(IconProps{Name: icon.Chevron, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
		})
	})

	sel.Popup(func(panel ui.Element) {
		panel = MenuPanel(panel, 0)
		panel.Children(func() {
			ui.Dynamic(func() {
				selected := p.Selected.Get()
				rows := MenuRowList()
				rows.Children(func() {
					for _, o := range p.Options {
						option := o
						chosen := option.Value == selected
						row := sel.Item(option.Value)
						MenuRow(row, MenuRowProps{Chosen: chosen, Disabled: option.Disabled, Build: func() {
							if option.Icon != "" {
								Icon(IconProps{Name: option.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
							}
							styleText(ui.Text(option.Label), t.Text.Body).Style(s.Grow(1))
							if chosen {
								Icon(IconProps{Name: icon.Check, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
							}
						}})
					}
				})
			})
		})
	})
	return trigger
}
