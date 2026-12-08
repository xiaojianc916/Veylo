// Package view renders the model picker. It reads the signals the models
// module owns, so a frame never touches the database.
package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type Option struct {
	ID     string
	Name   string
	Detail string
	Tools  bool
}

// Picker is the composer's model menu. The module owns it: it sets Options and
// ActiveID when it reloads its profiles, and the trigger follows them.
type Picker struct {
	Options  *ui.Signal[[]Option]
	ActiveID *ui.Signal[string]
	// Open is the menu's state, owned here so it outlives a rebuild.
	Open     *ui.Signal[bool]
	OnSelect func(id string)
}

// NewPicker returns a Picker with its signals made.
func NewPicker() *Picker {
	p := &Picker{}
	p.ensure()
	return p
}

// ensure makes the signals a zero Picker lacks, so a struct literal works as
// well as NewPicker.
func (p *Picker) ensure() {
	if p.Options == nil {
		p.Options = ui.NewSignalFunc([]Option(nil), nil)
	}
	if p.ActiveID == nil {
		p.ActiveID = ui.NewSignal("")
	}
	if p.Open == nil {
		p.Open = ui.NewSignal(false)
	}
}

func (p *Picker) View() ui.Element {
	p.ensure()
	t := theme.T()
	parts := ui.MenuBase(p.Open)
	trigger := parts.Trigger
	trigger = trigger.Style(
		s.Height(t.Size.ControlSM), s.Padding(0, t.Space.Px8), s.Radius(t.Radius.Control),
		s.Gap(t.Space.Px4), s.Align(s.Center),
	)
	trigger.Children(func() {
		ui.Dynamic(func() {
			name := locales.ModelPickerChoose()
			active := p.ActiveID.Get()
			for _, option := range p.Options.Get() {
				if option.ID == active {
					name = option.Name
				}
			}
			comp.Text(comp.TextProps{Text: name, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		})
		comp.Icon(comp.IconProps{Name: icon.Chevron, Size: t.Size.IconSM})
	})
	// The panel is made as the menu opens, as every menu's is: the options it
	// offers are the ones loaded then.
	parts.Popup(func(panel ui.Element) {
		panel = comp.MenuPanel(panel, 0)
		panel.Children(func() {
			options := p.Options.Peek()
			if len(options) == 0 {
				comp.Text(comp.TextProps{Text: locales.ModelPickerEmpty(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle}).Style(s.Padding(0, t.Space.Px8))
				return
			}
			active := p.ActiveID.Peek()
			rows := comp.MenuRowList()
			rows.Children(func() {
				for _, option := range options {
					opt := option
					row := parts.Item()
					row.Label(opt.Name)
					comp.MenuRow(row, comp.MenuRowProps{Chosen: opt.ID == active, OnClick: func() {
						if p.OnSelect != nil {
							p.OnSelect(opt.ID)
						}
					}, Build: func() {
						ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px0)).Children(func() {
							comp.Text(comp.TextProps{Text: opt.Name, Style: t.Text.Body, Color: t.Color.Fg.Default})
							comp.Text(comp.TextProps{Text: opt.Detail, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
						})
						if opt.Tools {
							comp.Badge(comp.BadgeProps{Label: "tools", Tone: comp.RoleNeutral})
						}
						if opt.ID == active {
							comp.Icon(comp.IconProps{Name: icon.Check, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
						}
					}})
				}
			})
		})
	})
	return trigger
}
