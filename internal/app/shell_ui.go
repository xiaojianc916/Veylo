package app

// The shell's small controls, built only from design tokens. They replace the
// old palette helpers: no color or size literals live here, and every value
// comes from the resolved token set.

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/ui/comp"
	"poietica/internal/ui/theme"
	"poietica/internal/workbench/shell"
)

// shellButton is Poietica's compact push button in a shell page.
func shellButton(c *ui.Context, label, iconName string, variant comp.Variant, onClick func()) ui.Element {
	t := theme.T(c)
	textColor := t.Color.Fg.Default
	bg := ui.Transparent
	switch variant {
	case comp.Primary:
		bg = t.Color.Accent.Solid
		textColor = t.Color.Accent.OnSolid
	case comp.Secondary:
		bg = t.Color.Bg.Sunken
	case comp.Danger:
		bg = t.Color.Danger.Subtle
		textColor = t.Color.Danger.Fg
	}
	b := ui.ButtonBase(c).Height(t.Size.ControlMD).Radius(t.Radius.Control).
		Padding(0, t.Space.Px12).Gap(t.Space.Px6).
		AlignItems(ui.Center).AlignSelf(ui.Start).Label(label)
	switch {
	case b.Hovered() && variant == comp.Ghost:
		b.Background(t.Color.State.Hover)
	case b.Hovered() && variant == comp.Primary:
		b.Background(t.Color.Accent.SolidHover)
	case b.Hovered() && variant == comp.Secondary:
		b.Background(t.Color.State.Hover)
	case bg != ui.Transparent:
		b.Background(bg)
	}
	if b.IsDisabled() {
		b.Opacity(0.45)
	}
	b.Children(func() {
		if iconName != "" {
			ui.Icon(c, icon(iconName)).FontSize(t.Size.IconMD).TextColor(textColor)
		}
		ui.Text(c, label).FontSize(t.Text.Body.Size).TextColor(textColor)
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// shellIconButton is a square icon control. size is a shell metric, not a
// design token, because the title bar and sidebar pick their own density.
func shellIconButton(c *ui.Context, iconName, label string, size float32, active bool, onClick func()) ui.Element {
	t := theme.T(c)
	b := ui.ButtonBase(c).Size(size, size).Radius(t.Radius.Control).Center().Label(label)
	if active || b.Hovered() {
		b.Background(t.Color.State.SelectedInactive)
	}
	color := t.Color.Fg.Muted
	if active || b.Hovered() {
		color = t.Color.Fg.Default
	}
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(t.Size.IconMD).TextColor(color)
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// shellInput is a shell text field with the token frame.
func shellInput(c *ui.Context, value *string, placeholder, label string) ui.Element {
	t := theme.T(c)
	e := ui.TextInputBase(c, value).Height(t.Size.ControlMD).Radius(t.Radius.Control).
		Padding(0, t.Space.Px8).FontSize(t.Text.Body.Size)
	e.Background(t.Color.Bg.Surface)
	border := t.Color.Border.Default
	if e.Focused() {
		border = t.Color.Border.Focus
	} else if e.Hovered() {
		border = t.Color.Border.Strong
	}
	e.Border(t.Border.Default, border)
	e.Placeholder(placeholder)
	if label != "" {
		e.Label(label)
	}
	return e
}

// shellCard is the settings/content surface.
func shellCard(c *ui.Context, padding float32, fn func()) ui.Element {
	t := theme.T(c)
	card := ui.Column(c).Background(t.Color.Bg.Surface).Radius(t.Radius.Card).
		Padding(padding).Border(t.Border.Default, t.Color.Border.Subtle).
		Gap(t.Space.Px8)
	card.Children(fn)
	return card
}

// shellNavRow is a sidebar or settings navigation row.
func shellNavRow(c *ui.Context, label, iconName string, active bool, onClick func()) ui.Element {
	t := theme.T(c)
	b := ui.ButtonBase(c).Height(shell.NavRowHeight).FillWidth().Radius(t.Radius.Control).
		Padding(0, t.Space.Px8).Gap(t.Space.Px8).AlignItems(ui.Center).Label(label)
	if active || b.Hovered() {
		b.Background(t.Color.State.SelectedInactive)
	}
	color := t.Color.Fg.Muted
	if active || b.Hovered() {
		color = t.Color.Fg.Default
	}
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(t.Size.IconMD).TextColor(color)
		ui.Text(c, label).FontSize(t.Text.Label.Size).FontWeight(t.Text.Label.Weight).
			TextColor(color).Grow(1).SingleLine()
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// shellDivider is the internal card rule.
func shellDivider(c *ui.Context) ui.Color {
	return theme.T(c).Color.Border.Subtle
}
