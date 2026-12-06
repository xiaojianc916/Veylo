package comp

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/locales"

	"poietica/internal/ui/icon"
	"poietica/internal/ui/theme"
)

// PopoverProps configures Popover.
type PopoverProps struct {
	Open *bool
	// Trigger builds the anchor. It runs in the current parent, so the
	// popover appears where the caller placed the trigger.
	Trigger func()
	// Build fills the panel.
	Build func(panel ui.Element)
	// Width is the panel's fixed width; zero sizes it to its content.
	Width float32
}

// Popover is a floating panel anchored to a trigger.
func Popover(c *ui.Context, p PopoverProps) ui.Element {
	t := theme.T(c)
	if p.Open == nil {
		return ui.Element{}
	}
	// The anchor is a zero-size row carrying the trigger's content; the panel
	// attaches to it.
	anchor := ui.Row(c).Width(0).Height(0)
	anchor.Children(func() {
		if p.Trigger != nil {
			p.Trigger()
		}
	})
	ui.PopoverBase(c, anchor, p.Open, func(panel ui.Element) {
		panel.Padding(t.Space.Px6).Radius(t.Radius.Card).
			Background(t.Color.Bg.Raised).Border(t.Border.Default, t.Color.Border.Default)
		panel = elevation(panel, t.Elevation.Overlay)
		if p.Width > 0 {
			panel.Width(p.Width)
		}
		panel.Children(func() {
			if p.Build != nil {
				p.Build(panel)
			}
		})
	})
	return anchor
}

// DialogAction is a button in a dialog's footer.
type DialogAction struct {
	Label   string
	Variant Variant
	// OnClick runs when pressed. It may close the dialog.
	OnClick func()
}

// DialogProps configures Dialog.
type DialogProps struct {
	Open  *bool
	Title string
	Icon  icon.Name
	Width float32
	// Body builds the dialog's content.
	Body func()
	// Actions are footer buttons, right-aligned.
	Actions []DialogAction
	// A11yName names the dialog; it defaults to Title.
	A11yName string
}

// Dialog is a modal card over the window.
func Dialog(c *ui.Context, p DialogProps) ui.Element {
	t := theme.T(c)
	if p.Open == nil {
		return ui.Element{}
	}
	return ui.DialogBase(c, p.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(t.Color.Scrim)
		width := p.Width
		if width <= 0 {
			width = 440
		}
		panel.Width(width).Padding(t.Space.Px20).Gap(t.Space.Px16).
			Radius(t.Radius.Panel).Background(t.Color.Bg.Raised).
			Border(t.Border.Default, t.Color.Border.Default)
		panel = elevation(panel, t.Elevation.Modal)
		name := p.A11yName
		if name == "" {
			name = p.Title
		}
		if name != "" {
			panel.Label(name)
		}
		panel.Children(func() {
			if p.Icon != "" || p.Title != "" {
				header := ui.Column(c).Gap(t.Space.Px6)
				_ = header
				if p.Icon != "" {
					iconRow := ui.Row(c).Width(t.Size.IconLG * 2).Height(t.Size.IconLG * 2)
					iconRow.Background(t.Color.Accent.Subtle).Radius(t.Radius.Card).
						AlignItems(ui.Center).Justify(ui.Center)
					Icon(c, IconProps{Name: p.Icon, Size: t.Size.IconLG, Color: t.Color.Accent.Fg})
				}
				if p.Title != "" {
					styleText(ui.Text(c, p.Title), t.Text.Title).TextColor(t.Color.Fg.Default)
				}
			}
			if p.Body != nil {
				p.Body()
			}
			if len(p.Actions) > 0 {
				ui.Row(c).Gap(t.Space.Px8).Justify(ui.End).Children(func() {
					for _, action := range p.Actions {
						a := action
						btn := Button(c, ButtonProps{Label: a.Label, Variant: a.Variant})
						if btn.Clicked() && a.OnClick != nil {
							a.OnClick()
						}
					}
				})
			}
		})
	})
}

// AlertDialogProps configures AlertDialog.
type AlertDialogProps struct {
	Open      *bool
	Title     string
	Message   string
	Confirm   string
	Cancel    string
	Danger    bool
	OnConfirm func()
}

// AlertDialog asks for confirmation of one action.
func AlertDialog(c *ui.Context, p AlertDialogProps) ui.Element {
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
	return Dialog(c, DialogProps{
		Open:  p.Open,
		Title: p.Title,
		Width: 400,
		Body: func() {
			t := theme.T(c)
			styleText(ui.Text(c, p.Message), t.Text.Body).
				TextColor(t.Color.Fg.Muted).MaxLines(8)
		},
		Actions: []DialogAction{
			{Label: cancel, Variant: Secondary, OnClick: func() { *p.Open = false }},
			{Label: confirm, Variant: variant, OnClick: func() {
				if p.OnConfirm != nil {
					p.OnConfirm()
				}
				*p.Open = false
			}},
		},
	})
}

// ToastProps configures Toast.
type ToastProps struct {
	Text string
	Tone Role
	Icon icon.Name
}

// Toast draws a short, inverted message. The shell positions it.
func Toast(c *ui.Context, p ToastProps) ui.Element {
	t := theme.T(c)
	name := p.Icon
	if name == "" {
		name = icon.Check
		if p.Tone == RoleDanger {
			name = icon.Warning
		}
	}
	e := ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).
		Padding(t.Space.Px8, t.Space.Px16).Radius(t.Radius.Control).
		Background(t.Color.Bg.Inverse)
	e.Children(func() {
		Icon(c, IconProps{Name: name, Size: t.Size.IconSM, Color: t.Color.Fg.OnInverse})
		styleText(ui.Text(c, p.Text), t.Text.Body).TextColor(t.Color.Fg.OnInverse)
	})
	return e
}

// MenuAction is one row of a menu.
type MenuAction struct {
	Label     string
	Icon      icon.Name
	Shortcut  string
	Disabled  bool
	Separator bool
	// Checked, when non-nil, draws the row as a check item.
	Checked *bool
	OnClick func()
}

// MenuProps configures Menu.
type MenuProps struct {
	Open *bool
	// Trigger builds the menu button's content.
	Trigger func()
	Items   []MenuAction
	Width   float32
	// TriggerHeight and TriggerRadius override the trigger frame. Zero keeps
	// the default control size.
	TriggerHeight float32
	TriggerRadius float32
}

// Menu is a dropdown menu anchored to its trigger.
func Menu(c *ui.Context, p MenuProps) ui.Element {
	t := theme.T(c)
	parts := ui.MenuBase(c, p.Open)
	trigger := parts.Trigger
	height := t.Size.ControlMD
	if p.TriggerHeight > 0 {
		height = p.TriggerHeight
	}
	radius := t.Radius.Control
	if p.TriggerRadius > 0 {
		radius = p.TriggerRadius
	}
	trigger.Height(height).Padding(0, t.Space.Px8).Radius(radius)
	trigger.Children(func() {
		if p.Trigger != nil {
			p.Trigger()
		}
	})
	parts.Popup(func(panel ui.Element) {
		panel.Padding(t.Space.Px4).Radius(t.Radius.Card).
			Background(t.Color.Bg.Raised).Border(t.Border.Default, t.Color.Border.Default)
		panel = elevation(panel, t.Elevation.Overlay)
		if p.Width > 0 {
			panel.Width(p.Width)
		}
		panel.Children(func() {
			for _, action := range p.Items {
				if action.Separator {
					ui.Divider(c).Height(t.Border.Default).MarginY(t.Space.Px4).
						Background(t.Color.Border.Subtle)
					continue
				}
				a := action
				item := parts.Item()
				item.Padding(t.Space.Px6, t.Space.Px8).Radius(t.Space.Px6).
					Gap(t.Space.Px8).AlignItems(ui.Center)
				if a.Disabled {
					item.Disabled(true)
				}
				if item.Highlighted() {
					item.Background(t.Color.Accent.Solid).TextColor(t.Color.Accent.OnSolid)
				}
				item.Children(func() {
					if a.Checked != nil {
						if *a.Checked {
							Icon(c, IconProps{Name: icon.Check, Size: t.Size.IconSM})
						} else {
							ui.Row(c).Width(t.Size.IconSM)
						}
					}
					if a.Icon != "" {
						Icon(c, IconProps{Name: a.Icon, Size: t.Size.IconSM})
					}
					styleText(ui.Text(c, a.Label), t.Text.Body).Grow(1)
					if a.Shortcut != "" {
						styleText(ui.Text(c, a.Shortcut), t.Text.Caption).
							TextColor(t.Color.Fg.Subtle)
					}
				})
				if item.Clicked() && a.OnClick != nil {
					a.OnClick()
					if p.Open != nil {
						*p.Open = false
					}
				}
			}
		})
	})
	return trigger
}

// TooltipProps configures Tooltip.
type TooltipProps struct {
	Text string
	// Builds the anchor.
	Trigger func()
}

// Tooltip shows Text while the pointer rests on the trigger.
func Tooltip(c *ui.Context, p TooltipProps) ui.Element {
	t := theme.T(c)
	anchor := ui.Row(c)
	anchor.Children(func() {
		if p.Trigger != nil {
			p.Trigger()
		}
	})
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.Padding(t.Space.Px4, t.Space.Px8).Radius(t.Space.Px6).
			Background(t.Color.Bg.Inverse)
		tip.Children(func() {
			styleText(ui.Text(c, p.Text), t.Text.Caption).TextColor(t.Color.Fg.OnInverse)
		})
	})
	return anchor
}
