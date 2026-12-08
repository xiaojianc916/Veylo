package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"

	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type PopoverProps struct {
	Open *ui.Signal[bool]
	// Trigger builds the anchor. It runs in the current parent, so the
	// popover appears where the caller placed the trigger.
	Trigger func()
	Build   func(panel ui.Element)
	// Width is the panel's fixed width; zero sizes it to its content.
	Width float32
}

func Popover(p PopoverProps) ui.Element {
	if p.Open == nil {
		return ui.Element{}
	}
	anchor := ui.Row().Style(s.Width(0), s.Height(0))
	anchor.Children(func() {
		if p.Trigger != nil {
			p.Trigger()
		}
	})
	ui.PopoverBase(anchor, p.Open, func(panel ui.Element) {
		panel = MenuPanel(panel, p.Width)
		panel.Children(func() {
			if p.Build != nil {
				p.Build(panel)
			}
		})
	})
	return anchor
}

type DialogAction struct {
	Label   string
	Variant Variant
	// OnClick runs when pressed. It may close the dialog.
	OnClick func()
}

type DialogProps struct {
	Open  *ui.Signal[bool]
	Title string
	Icon  icon.Name
	Width float32
	Body  func()
	// Actions are footer buttons, right-aligned.
	Actions []DialogAction
	// A11yName names the dialog; it defaults to Title.
	A11yName string
}

func Dialog(p DialogProps) ui.Element {
	t := theme.T()
	if p.Open == nil {
		return ui.Element{}
	}
	ui.DialogBase(p.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(t.Color.Scrim))
		width := p.Width
		if width <= 0 {
			width = 440
		}
		panel = panel.Style(
			s.Width(width), s.Padding(t.Space.Px20), s.Gap(t.Space.Px16),
			s.Radius(t.Radius.Panel), s.Background(t.Color.Bg.Raised),
			s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default),
		)
		panel = elevation(panel, t.Elevation.Modal)
		name := p.A11yName
		if name == "" {
			name = p.Title
		}
		if name != "" {
			panel = panel.Label(name)
		}
		panel.Children(func() {
			if p.Icon != "" || p.Title != "" {
				ui.Column().Style(s.Gap(t.Space.Px6)).Children(func() {
					if p.Icon != "" {
						ui.Row().Style(
							s.Width(t.Size.IconLG*2), s.Height(t.Size.IconLG*2),
							s.Background(t.Color.Accent.Subtle), s.Radius(t.Radius.Card),
							s.Align(s.Center), s.Justify(s.Center),
						).Children(func() {
							Icon(IconProps{Name: p.Icon, Size: t.Size.IconLG, Color: t.Color.Accent.Fg})
						})
					}
					if p.Title != "" {
						styleText(ui.Text(p.Title), t.Text.Title).Style(s.TextColor(t.Color.Fg.Default))
					}
				})
			}
			if p.Body != nil {
				p.Body()
			}
			if len(p.Actions) > 0 {
				ui.Row().Style(s.Gap(t.Space.Px8), s.Justify(s.End)).Children(func() {
					for _, action := range p.Actions {
						a := action
						btn := Button(ButtonProps{Label: a.Label, Variant: a.Variant})
						if a.OnClick != nil {
							btn.OnClick(a.OnClick)
						}
					}
				})
			}
		})
	})
	// DialogBase draws its own root; nothing else is returned.
	return ui.Element{}
}

type AlertDialogProps struct {
	Open      *ui.Signal[bool]
	Title     string
	Message   string
	Confirm   string
	Cancel    string
	Danger    bool
	OnConfirm func()
}

func AlertDialog(p AlertDialogProps) ui.Element {
	confirm, cancel := p.Confirm, p.Cancel
	if confirm == "" {
		confirm = locales.DsOk()
	}
	if cancel == "" {
		cancel = locales.DsCancel()
	}
	variant := Primary
	if p.Danger {
		variant = Danger
	}
	return Dialog(DialogProps{
		Open:  p.Open,
		Title: p.Title,
		Width: 400,
		Body: func() {
			t := theme.T()
			styleText(ui.Text(p.Message), t.Text.Body).
				Style(s.TextColor(t.Color.Fg.Muted), s.MaxLines(8))
		},
		Actions: []DialogAction{
			{Label: cancel, Variant: Secondary, OnClick: func() { p.Open.Set(false) }},
			{Label: confirm, Variant: variant, OnClick: func() {
				if p.OnConfirm != nil {
					p.OnConfirm()
				}
				p.Open.Set(false)
			}},
		},
	})
}

type ToastProps struct {
	Text string
	Tone Role
	Icon icon.Name
}

// Toast draws a short, inverted message; the shell positions it.
func Toast(p ToastProps) ui.Element {
	t := theme.T()
	name := p.Icon
	if name == "" {
		name = icon.Check
		if p.Tone == RoleDanger {
			name = icon.Warning
		}
	}
	e := ui.Row().Style(s.Gap(t.Space.Px8), s.Align(s.Center), s.Padding(t.Space.Px8, t.Space.Px16), s.Radius(t.Radius.Control), s.Background(t.Color.Bg.Inverse))
	e.Children(func() {
		Icon(IconProps{Name: name, Size: t.Size.IconSM, Color: t.Color.Fg.OnInverse})
		styleText(ui.Text(p.Text), t.Text.Body).Style(s.TextColor(t.Color.Fg.OnInverse))
	})
	return e
}

type MenuAction struct {
	Label     string
	Icon      icon.Name
	Shortcut  string
	Disabled  bool
	Separator bool
	// Checked, when non-nil, draws the row as a check item.
	Checked *ui.Signal[bool]
	OnClick func()
}

type MenuProps struct {
	Open    *ui.Signal[bool]
	Trigger func()
	Items   []MenuAction
	Width   float32
	// TriggerHeight and TriggerRadius override the trigger frame. Zero keeps
	// the default control size.
	TriggerHeight float32
	TriggerRadius float32
}

func Menu(p MenuProps) ui.Element {
	t := theme.T()
	parts := ui.MenuBase(p.Open)
	trigger := parts.Trigger
	height := t.Size.ControlMD
	if p.TriggerHeight > 0 {
		height = p.TriggerHeight
	}
	radius := t.Radius.Control
	if p.TriggerRadius > 0 {
		radius = p.TriggerRadius
	}
	trigger = trigger.Style(s.Height(height), s.Padding(0, t.Space.Px8), s.Radius(radius))
	trigger.Children(func() {
		if p.Trigger != nil {
			p.Trigger()
		}
	})
	parts.Popup(func(panel ui.Element) {
		panel = MenuPanel(panel, p.Width)
		panel.Children(func() {
			for _, action := range p.Items {
				if action.Separator {
					ui.Divider().Style(s.Height(t.Border.Hairline), s.Margin(t.Space.Px4, 0, t.Space.Px4, 0), s.Background(t.Color.Border.Subtle))
					continue
				}
				a := action
				item := parts.Item()
				MenuRow(item, MenuRowProps{Disabled: a.Disabled, OnClick: func() {
					if a.OnClick != nil {
						a.OnClick()
					}
					if p.Open != nil {
						p.Open.Set(false)
					}
				}, Build: func() {
					if a.Checked != nil {
						checked := a.Checked
						ui.Show(func() bool { return checked.Get() }, func() {
							Icon(IconProps{Name: icon.Check, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
						}, func() {
							ui.Row().Style(s.Width(t.Size.IconSM))
						})
					}
					if a.Icon != "" {
						Icon(IconProps{Name: a.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
					}
					styleText(ui.Text(a.Label), t.Text.Body).Style(s.Grow(1))
					if a.Shortcut != "" {
						styleText(ui.Text(a.Shortcut), t.Text.Caption).Style(s.TextColor(t.Color.Fg.Subtle))
					}
				}})
			}
		})
	})
	return trigger
}

type TooltipProps struct {
	Text    string
	Trigger func()
}

func Tooltip(p TooltipProps) ui.Element {
	t := theme.T()
	anchor := ui.Row()
	anchor.Children(func() {
		if p.Trigger != nil {
			p.Trigger()
		}
	})
	ui.TooltipBase(anchor, p.Text, func(tip ui.Element) {
		tip = tip.Style(s.Padding(t.Space.Px4, t.Space.Px8), s.Radius(t.Space.Px6), s.Background(t.Color.Bg.Inverse))
		tip.Children(func() {
			styleText(ui.Text(p.Text), t.Text.Caption).Style(s.TextColor(t.Color.Fg.OnInverse))
		})
	})
	return anchor
}
