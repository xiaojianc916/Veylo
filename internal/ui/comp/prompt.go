package comp

import (
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type PromptInputProps struct {
	Value       *string
	Placeholder string
	A11yName    string
	// MinHeight is the idle editor height. Zero uses the product's 2.5-line
	// editor (65 DIP).
	MinHeight float32
	// OnKey handles editor keys such as submit.
	OnKey func(ui.TextKey) bool
	// Focused, when non-nil, receives the editor's focus state so the owner
	// can publish the composer.focused context key.
	Focused *bool
	// Key is the editor's stable key for automation and tests. Optional.
	Key     string
	Toolbar func()
}

// PromptInput is the composer card from the product's conversation kit: one
// 16 DIP frame, a borderless editor, and a 32 DIP submit control. It owns the
// component-layer metrics that do not belong in the theme.
func PromptInput(c *ui.Context, p PromptInputProps) ui.Element {
	t := theme.T(c)
	card := ui.Column(c).FillWidth().Radius(16).
		Background(t.Color.Bg.Input).
		Border(t.Border.Default, t.Color.Fg.Default.Alpha(0.09))
	// The composer floats over the transcript in a conversation, and sits on
	// the draft page; the soft lift works for both in either appearance.
	card = elevation(card, t.Elevation.Raised)
	minHeight := p.MinHeight
	if minHeight <= 0 {
		minHeight = 65
	}
	card.Children(func() {
		if p.Key != "" {
			// A TextArea takes its key before construction.
			c.Key(p.Key)
		}
		editor := ui.TextAreaBase(c, p.Value).Lines(2, 10).
			FontSize(14).LineHeight(1.625).Padding(16, 16, 0, 16).
			Background(ui.Transparent).BorderWidth(0, 0, 0, 0).
			PlaceholderColor(t.Color.Fg.Default.Alpha(0.40)).
			Placeholder(p.Placeholder).MinHeight(minHeight)
		if p.A11yName != "" {
			editor = editor.Label(p.A11yName)
		}
		if p.OnKey != nil {
			editor.OnTextKey(p.OnKey)
		}
		if p.Focused != nil {
			*p.Focused = editor.FocusVisible()
		}
		if p.Toolbar != nil {
			ui.Row(c).Padding(8, 10, 10, 10).Gap(6).AlignItems(ui.Center).Children(p.Toolbar)
		}
	})
	return card
}

type PromptRoundButtonProps struct {
	Icon     icon.Name
	A11yName string
	OnClick  func()
}

// PromptRoundButton is the 26 DIP circular control that starts the composer
// toolbar.
func PromptRoundButton(c *ui.Context, p PromptRoundButtonProps) ui.Element {
	t := theme.T(c)
	b := ui.ButtonBase(c).Size(26, 26).Radius(t.Radius.Pill).Center().Label(p.A11yName)
	color := t.Color.Fg.Muted
	if b.Hovered() {
		b.Background(t.Color.State.Hover)
		color = t.Color.Fg.Default
	}
	b.Children(func() {
		Icon(c, IconProps{Name: p.Icon, Size: t.Size.IconMD, Color: color})
	})
	if p.OnClick != nil {
		b.OnClick(p.OnClick)
	}
	return b
}

type PromptModeChipProps struct {
	Icon  icon.Name
	Label string
	// Alert inks the chip for irreversible postures such as full access.
	Alert    bool
	A11yName string
}

// promptChipText is the mode chip's label size, between the label and body
// text roles.
const promptChipText float32 = 13

// PromptModeChip is the approval-posture pill. It is a trigger only: the
// caller attaches the menu, because the options are product copy.
func PromptModeChip(c *ui.Context, p PromptModeChipProps) ui.Element {
	t := theme.T(c)
	ink := t.Color.Fg.Muted
	if p.Alert {
		ink = t.Color.Alert
	}
	b := ui.ButtonBase(c).Height(26).Radius(t.Radius.Pill).
		Padding(0, 10, 0, 6).Gap(6).AlignItems(ui.Center).Label(p.A11yName)
	if b.Hovered() {
		b.Background(t.Color.State.Hover)
	}
	b.Children(func() {
		Icon(c, IconProps{Name: p.Icon, Size: t.Size.IconMD, Color: ink})
		ui.Text(c, p.Label).FontSize(promptChipText).TextColor(ink).SingleLine()
	})
	return b
}

type PromptModelChipProps struct {
	Name string
	// Band is the model's reasoning level; empty hides it.
	Band     string
	A11yName string
}

// PromptModelChip is the composer's model label: the name in Model ink and
// the reasoning level a step quieter. The caller attaches the picker.
func PromptModelChip(c *ui.Context, p PromptModelChipProps) ui.Element {
	t := theme.T(c)
	b := ui.ButtonBase(c).Height(28).Radius(t.Radius.Pill).Padding(0, t.Space.Px8).
		Gap(t.Space.Px8).AlignItems(ui.Center).Label(p.A11yName)
	if b.Hovered() {
		b.Background(t.Color.State.Hover)
	}
	b.Children(func() {
		styleText(ui.Text(c, p.Name), t.Text.Body).TextColor(t.Color.Fg.Model).SingleLine()
		if p.Band != "" {
			styleText(ui.Text(c, p.Band), t.Text.Body).TextColor(t.Color.Fg.ModelBand).SingleLine()
		}
	})
	return b
}

type PromptSendProps struct {
	Disabled bool
	A11yName string
	OnClick  func()
}

// PromptSend is the 32 DIP circular submit control: solid accent with an inset
// top highlight and a one-pixel glow, or the idle accent when disabled.
func PromptSend(c *ui.Context, p PromptSendProps) ui.Element {
	t := theme.T(c)
	b := ui.ButtonBase(c).Size(32, 32).Radius(t.Radius.Pill).Center().Label(p.A11yName)
	if p.Disabled {
		b.Background(t.Color.AccentIdle)
	} else {
		bg := t.Color.Accent.Solid
		if b.Hovered() {
			bg = t.Color.Accent.SolidHover
		}
		b.Background(bg)
		b.InsetShadow(0, 1, 0, 0, t.Color.Accent.OnSolid.Alpha(0.28))
		b.Shadow(0, 1, 2, 0, t.Color.Accent.Solid.Alpha(0.32))
	}
	b.Children(func() {
		Icon(c, IconProps{Name: icon.Up, Size: t.Size.IconMD, Color: t.Color.Accent.OnSolid})
	})
	if p.OnClick != nil && !p.Disabled {
		b.OnClick(p.OnClick)
	}
	return b
}

// PromptPillProps configures the 26 DIP chips on the composer toolbar.
type PromptPillProps struct {
	Label    string
	Selected bool
	Build    func()
	OnClick  func()
}

func PromptPill(c *ui.Context, p PromptPillProps) ui.Element {
	t := theme.T(c)
	b := ui.ButtonBase(c).Height(26).Radius(t.Radius.Pill).
		Padding(0, 10, 0, 8).Gap(6).AlignItems(ui.Center)
	switch {
	case p.Selected:
		b.Background(t.Color.State.Selected)
	case b.Hovered():
		b.Background(t.Color.State.Hover)
	}
	b.Children(func() {
		if p.Build != nil {
			p.Build()
			return
		}
		styleText(ui.Text(c, p.Label), t.Text.Caption).TextColor(t.Color.Fg.Muted)
	})
	if p.OnClick != nil {
		b.OnClick(p.OnClick)
	}
	return b
}
