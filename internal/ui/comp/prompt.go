package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type PromptInputProps struct {
	Value       *ui.Signal[string]
	Placeholder string
	A11yName    string
	// MinHeight is the idle editor height. Zero uses the product's 2.5-line
	// editor (65 DIP).
	MinHeight float32
	// OnKey handles editor keys such as submit.
	OnKey func(ui.TextKey) bool
	// Focused, when non-nil, receives the editor's focus state so the owner
	// can publish the composer.focused context key.
	Focused *ui.Signal[bool]
	// Key is the editor's stable key for automation and tests. Optional.
	Key     string
	Toolbar func()
}

// PromptRadius is the composer card's corner: half the 32 DIP control plus
// two. The shelf under the card repeats it, so the card's bottom edge stays
// visible above the strip.
const PromptRadius float32 = 18

// PromptInput is the composer card from the product's conversation kit: one
// frame at PromptRadius, a borderless editor, and a 32 DIP submit control. It
// owns the component-layer metrics that do not belong in the theme.
func PromptInput(p PromptInputProps) ui.Element {
	t := theme.T()
	card := ui.Column().Style(
		s.Width(s.Fill), s.Radius(PromptRadius), s.Background(t.Color.Bg.Input),
		s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Fg.Default.Alpha(0.09)),
	)
	// The composer floats over the transcript in a conversation, and sits on
	// the draft page; the soft lift works for both in either appearance.
	card = elevation(card, t.Elevation.Raised)
	minHeight := p.MinHeight
	if minHeight <= 0 {
		minHeight = 65
	}
	card.Children(func() {
		editor := ui.TextAreaBase(p.Value)
		editor = editor.Lines(2, 10).Placeholder(p.Placeholder)
		if p.OnKey != nil {
			editor = editor.OnTextKey(p.OnKey)
		}
		el := editor.Element.Style(
			s.FontSize(14), s.LineHeight(1.625), s.Padding(16, 16, 0, 16),
			s.Background(s.Transparent), s.PlaceholderColor(t.Color.Fg.Default.Alpha(0.40)),
			s.MinHeight(minHeight), s.BorderWidth(0),
		)
		if p.Key != "" {
			el = el.Key(p.Key)
		}
		if p.A11yName != "" {
			el = el.Label(p.A11yName)
		}
		if p.Focused != nil {
			focused := p.Focused
			el.OnFocus(func(f bool) { focused.Set(f) })
		}
		if p.Toolbar != nil {
			ui.Row().Style(s.Padding(8, 10, 10, 10), s.Gap(6), s.Align(s.Center)).Children(p.Toolbar)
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
func PromptRoundButton(p PromptRoundButtonProps) ui.Element {
	t := theme.T()
	b := ui.ButtonBase().Group().Style(
		s.Width(26), s.Height(26), s.Radius(t.Radius.Pill), s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(t.Color.Bg.InputHover)),
	).Label(p.A11yName)
	b.Children(func() {
		Icon(IconProps{Name: p.Icon, Size: t.Size.IconMD, Color: t.Color.Fg.Muted}).
			Style(s.GroupHover(s.TextColor(t.Color.Fg.Default)))
	})
	if p.OnClick != nil {
		b = b.OnClick(p.OnClick)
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
func PromptModeChip(p PromptModeChipProps) ui.Element {
	t := theme.T()
	ink := t.Color.Fg.Muted
	if p.Alert {
		ink = t.Color.Alert
	}
	b := ui.ButtonBase().Style(
		s.Height(26), s.Radius(t.Radius.Pill), s.Padding(0, 10, 0, 6), s.Gap(6), s.Align(s.Center),
		s.Hover(s.Background(t.Color.Bg.InputHover)),
	).Label(p.A11yName)
	b.Children(func() {
		Icon(IconProps{Name: p.Icon, Size: t.Size.IconMD, Color: ink})
		ui.Text(p.Label).Style(s.FontSize(promptChipText), s.TextColor(ink), s.SingleLine(true))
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
func PromptModelChip(p PromptModelChipProps) ui.Element {
	t := theme.T()
	b := ui.ButtonBase().Style(
		s.Height(28), s.Radius(t.Radius.Pill), s.Padding(0, t.Space.Px8), s.Gap(t.Space.Px8), s.Align(s.Center),
		s.Hover(s.Background(t.Color.Bg.InputHover)),
	).Label(p.A11yName)
	b.Children(func() {
		styleText(ui.Text(p.Name), t.Text.Body).Style(s.TextColor(t.Color.Fg.Model), s.SingleLine(true))
		if p.Band != "" {
			styleText(ui.Text(p.Band), t.Text.Body).Style(s.TextColor(t.Color.Fg.ModelBand), s.SingleLine(true))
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
func PromptSend(p PromptSendProps) ui.Element {
	t := theme.T()
	b := ui.ButtonBase().Style(
		s.Width(32), s.Height(32), s.Radius(t.Radius.Pill), s.Align(s.Center), s.Justify(s.Center),
		s.Background(t.Color.Accent.Solid),
		s.Shadow(
			s.BoxShadow{Y: 1, Blur: 2, Color: t.Color.Accent.Solid.Alpha(0.32)},
			s.BoxShadow{Y: 1, Color: t.Color.Accent.OnSolid.Alpha(0.28), Inset: true},
		),
		s.Hover(s.Background(t.Color.Accent.SolidHover)),
		s.Disabled(s.Background(t.Color.AccentIdle)),
	).Label(p.A11yName)
	if p.Disabled {
		b = b.Disabled(true)
	}
	b.Children(func() {
		Icon(IconProps{Name: icon.Up, Size: t.Size.IconMD, Color: t.Color.Accent.OnSolid})
	})
	if p.OnClick != nil && !p.Disabled {
		b.OnClick(p.OnClick)
	}
	return b
}

type PromptStopProps struct {
	A11yName string
	OnClick  func()
}

// PromptStop is the composer's stop control. It takes the submit control's
// 32 DIP slot while a turn runs, in the quiet secondary face with a solid
// square, so the same corner that sent the message withdraws it.
func PromptStop(p PromptStopProps) ui.Element {
	t := theme.T()
	face := t.Color.Bg.InputHover
	b := ui.ButtonBase().Style(
		s.Width(32), s.Height(32), s.Radius(t.Radius.Pill), s.Align(s.Center), s.Justify(s.Center),
		s.Background(face),
		s.Hover(s.Background(face.Mix(t.Color.Bg.Input, 0.5))),
	).Label(p.A11yName)
	b.Children(func() {
		Icon(IconProps{Name: icon.Stop, Size: t.Size.IconMD, Color: t.Color.Fg.Default})
	})
	if p.OnClick != nil {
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

func PromptPill(p PromptPillProps) ui.Element {
	t := theme.T()
	b := ui.ButtonBase().Style(
		s.Height(26), s.Radius(t.Radius.Pill), s.Padding(0, 10, 0, 8), s.Gap(6), s.Align(s.Center),
		s.When(p.Selected, s.Background(t.Color.State.Selected)),
		s.Hover(s.Background(t.Color.State.Hover)),
	)
	b.Children(func() {
		if p.Build != nil {
			p.Build()
			return
		}
		styleText(ui.Text(p.Label), t.Text.Caption).Style(s.TextColor(t.Color.Fg.Muted))
	})
	if p.OnClick != nil {
		b.OnClick(p.OnClick)
	}
	return b
}
