// Package view renders the model picker. It reads only cached profiles, so a
// frame never touches the database.
package view

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/locales"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/theme"
)

// Option is one model profile as the picker draws it.
type Option struct {
	ID     string
	Name   string
	Detail string
	Tools  bool
}

// Picker shows the active model and lets the user choose another.
type Picker struct {
	Options  []Option
	ActiveID string
	// Open is the caller-owned menu state; it must stay stable across frames.
	Open     *bool
	OnSelect func(id string)
}

// View builds the trigger and its menu.
func (p *Picker) View(c *ui.Context) ui.Element {
	t := theme.T(c)
	open := p.Open
	if open == nil {
		open = new(bool)
	}
	parts := ui.MenuBase(c, open)
	trigger := parts.Trigger
	trigger.Height(t.Size.ControlSM).Padding(0, t.Space.Px8).Radius(t.Radius.Control).
		Gap(t.Space.Px4).AlignItems(ui.Center)
	trigger.Children(func() {
		name := locales.ModelPickerChoose()
		for _, option := range p.Options {
			if option.ID == p.ActiveID {
				name = option.Name
			}
		}
		comp.Text(c, comp.TextProps{Text: name, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		comp.Icon(c, comp.IconProps{Name: icon.Chevron, Size: t.Size.IconSM})
	})
	parts.Popup(func(panel ui.Element) {
		panel.Padding(t.Space.Px4).Radius(t.Radius.Card).
			Background(t.Color.Bg.Raised).Border(t.Border.Default, t.Color.Border.Default)
		panel.Children(func() {
			if len(p.Options) == 0 {
				comp.Text(c, comp.TextProps{Text: locales.ModelPickerEmpty(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				return
			}
			for _, option := range p.Options {
				pr := option
				item := parts.Item()
				item.Padding(t.Space.Px6, t.Space.Px8).Radius(t.Space.Px6).Gap(t.Space.Px6).AlignItems(ui.Center)
				active := pr.ID == p.ActiveID
				if item.Highlighted() {
					item.Background(t.Color.Accent.Solid).TextColor(t.Color.Accent.OnSolid)
				}
				item.Children(func() {
					ui.Column(c).Grow(1).Gap(t.Space.Px0).Children(func() {
						comp.Text(c, comp.TextProps{Text: pr.Name, Style: t.Text.Body, Color: t.Color.Fg.Default})
						comp.Text(c, comp.TextProps{Text: pr.Detail, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
					})
					if pr.Tools {
						comp.Badge(c, comp.BadgeProps{Label: "tools", Tone: comp.RoleNeutral})
					}
					if active {
						comp.Icon(c, comp.IconProps{Name: icon.Check, Size: t.Size.IconSM})
					}
				})
				if item.Clicked() && p.OnSelect != nil {
					p.OnSelect(pr.ID)
				}
			}
		})
	})
	return trigger
}
