package comp

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

// ComboboxProps configures an editable select. Value is the caller-owned text:
// typing edits it, choosing an option replaces it, and an option not in the
// list is allowed (a combobox, not a strict select).
type ComboboxProps struct {
	Value       *string
	Options     []Option[string]
	Placeholder string
	A11yName    string
	Disabled    bool
	// EmptyLabel is shown when nothing matches; empty uses the design system's
	// default sentence.
	EmptyLabel string
}

// Combobox is an input with a filtered menu of suggestions. The menu opens on
// focus and while typing; the caller owns the value, the component owns only
// the open state.
func Combobox(c *ui.Context, p ComboboxProps) ui.Element {
	t := theme.T(c)
	if p.Value == nil {
		empty := new(string)
		p.Value = empty
	}
	input := Input(c, InputProps{
		Value: p.Value, Placeholder: p.Placeholder, A11yName: p.A11yName, Disabled: p.Disabled,
	})
	if p.Disabled {
		return input
	}
	open := ui.Local(input, "combobox-open", func() bool { return false })
	st := StateOf(input)
	if st.Focused && !*open {
		*open = true
	}
	if !st.Focused {
		*open = false
	}
	if !*open {
		return input
	}
	query := strings.ToLower(strings.TrimSpace(*p.Value))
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
	ui.PopoverBase(c, input, open, func(panel ui.Element) {
		panel.AttachTo(input, ui.AnchorBottomStart, ui.AnchorTopStart)
		panel = MenuPanel(c, panel, 0)
		panel.Children(func() {
			if len(matches) == 0 {
				label := p.EmptyLabel
				if label == "" {
					label = locales.DsNoMatches()
				}
				styleText(ui.Text(c, label), t.Text.Caption).TextColor(t.Color.Fg.Subtle)
				return
			}
			rows := MenuRowList(c)
			rows.Children(func() {
				for _, o := range matches {
					option := o
					row := ui.ButtonBase(c).FillWidth().Label(option.Label)
					chosen := option.Label == *p.Value
					clicked := MenuRow(c, row, MenuRowProps{Chosen: chosen, Build: func() {
						if option.Icon != "" {
							Icon(c, IconProps{Name: option.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
						}
						styleText(ui.Text(c, option.Label), t.Text.Body).Grow(1)
						if chosen {
							Icon(c, IconProps{Name: icon.Check, Size: t.Size.IconSM, Color: t.Color.Fg.Default})
						}
					}})
					if clicked {
						*p.Value = option.Label
						*open = false
					}
				}
			})
		})
	})
	return input
}
