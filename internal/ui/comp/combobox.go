package comp

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

// ComboboxProps configures an editable select. Value is the caller-owned text:
// typing edits it, choosing an option replaces it, and an option not in the
// list is allowed (a combobox, not a strict select).
type ComboboxProps struct {
	Value       *ui.Signal[string]
	Options     []Option[string]
	Placeholder string
	A11yName    string
	Disabled    bool
	// Open, when non-nil, is the caller-owned state of the suggestion menu. A
	// caller that keeps the menu across rebuilds should pass its signal.
	Open *ui.Signal[bool]
	// EmptyLabel is shown when nothing matches; empty uses the design system's
	// default sentence.
	EmptyLabel string
}

// Combobox is an input with a filtered menu of suggestions. The menu opens on
// focus and while typing; the caller owns the value, the component owns only
// the open state.
func Combobox(p ComboboxProps) ui.Element {
	t := theme.T()
	if p.Value == nil {
		p.Value = ui.NewSignal("")
	}
	input := Input(InputProps{
		Value: p.Value, Placeholder: p.Placeholder, A11yName: p.A11yName, Disabled: p.Disabled,
	})
	if p.Disabled {
		return input
	}
	open := p.Open
	if open == nil {
		open = ui.NewSignal(false)
	}
	input = input.OnFocus(func(focused bool) {
		if focused {
			open.Set(true)
		}
	})
	ui.PopoverBase(input, open, func(panel ui.Element) {
		panel = MenuPanel(panel, 0)
		panel.Children(func() {
			ui.Dynamic(func() {
				value := p.Value.Get()
				query := strings.ToLower(strings.TrimSpace(value))
				var matches []Option[string]
				for _, o := range p.Options {
					if o.Disabled {
						continue
					}
					if query == "" || strings.Contains(strings.ToLower(o.Label), query) {
						matches = append(matches, o)
						if len(matches) >= 8 {
							break
						}
					}
				}
				if len(matches) == 0 {
					label := p.EmptyLabel
					if label == "" {
						label = locales.DsNoMatches()
					}
					styleText(ui.Text(label), t.Text.Caption).Style(s.TextColor(t.Color.Fg.Subtle))
					return
				}
				rows := MenuRowList()
				rows.Children(func() {
					for _, o := range matches {
						option := o
						row := ui.ButtonBase().Style(s.Width(s.Fill)).Label(option.Label)
						chosen := option.Label == value
						MenuRow(row, MenuRowProps{Chosen: chosen, Build: func() {
							if option.Icon != "" {
								Icon(IconProps{Name: option.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
							}
							styleText(ui.Text(option.Label), t.Text.Body).Style(s.Grow(1))
							if chosen {
								Icon(IconProps{Name: icon.Check, Size: t.Size.IconSM, Color: t.Color.Fg.Default})
							}
						}, OnClick: func() {
							p.Value.Set(option.Label)
							open.Set(false)
						}})
					}
				})
			})
		})
	})
	return input
}
