package pattern

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"

	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type EmptyStateProps struct {
	Icon        icon.Name
	Title       string
	Description string
	Action      func()
}

func EmptyState(p EmptyStateProps) ui.Element {
	t := theme.T()
	col := ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(t.Space.Px8), s.Padding(t.Space.Px24))
	col.Children(func() {
		if p.Icon != "" {
			comp.Icon(comp.IconProps{Name: p.Icon, Size: t.Size.IconLG * 1.5, Color: t.Color.Fg.Subtle})
		}
		comp.Text(comp.TextProps{Text: p.Title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		if p.Description != "" {
			comp.Text(comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle}).Style(s.MaxLines(3))
		}
		if p.Action != nil {
			p.Action()
		}
	})
	return col
}

type BannerProps struct {
	Title  string
	Text   string
	Tone   comp.Role
	Action func()
	// OnDismiss, when non-nil, shows a close button.
	OnDismiss func()
}

func Banner(p BannerProps) ui.Element {
	t := theme.T()
	role := comp.Role(p.Tone)
	var bg, fg s.Color
	switch role {
	case comp.RoleDanger:
		bg, fg = t.Color.Danger.Subtle, t.Color.Danger.Fg
	case comp.RoleWarning:
		bg, fg = t.Color.Warning.Subtle, t.Color.Warning.Fg
	case comp.RoleSuccess:
		bg, fg = t.Color.Success.Subtle, t.Color.Success.Fg
	case comp.RoleAccent, comp.RoleInfo:
		bg, fg = t.Color.Info.Subtle, t.Color.Info.Fg
	default:
		bg, fg = t.Color.Bg.Sunken, t.Color.Fg.Muted
	}
	row := ui.Row().Style(s.Gap(t.Space.Px12), s.Align(s.Center), s.Padding(t.Space.Px8, t.Space.Px12), s.Radius(t.Radius.Card), s.Background(bg))
	row.Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px2)).Children(func() {
			if p.Title != "" {
				comp.Text(comp.TextProps{Text: p.Title, Style: t.Text.BodyStrong, Color: fg})
			}
			if p.Text != "" {
				comp.Text(comp.TextProps{Text: p.Text, Style: t.Text.Caption, Color: fg}).Style(s.MaxLines(3))
			}
		})
		if p.Action != nil {
			p.Action()
		}
		if p.OnDismiss != nil {
			btn := comp.IconButton(comp.IconButtonProps{Icon: icon.Close, Size: comp.SizeSM, A11yName: locales.DsDismiss(), Variant: comp.Ghost})
			btn.OnClick(p.OnDismiss)
		}
	})
	return row
}

type SkeletonProps struct {
	Width  float32
	Height float32
	Lines  int
}

func Skeleton(p SkeletonProps) ui.Element {
	t := theme.T()
	if p.Lines > 0 {
		col := ui.Column().Style(s.Gap(t.Space.Px6))
		for i := 0; i < p.Lines; i++ {
			h := p.Height
			if h <= 0 {
				h = t.Text.Body.Size
			}
			bar := ui.Row().Style(s.Height(h), s.Radius(t.Space.Px4), s.Background(t.Color.Bg.Sunken))
			if width := float32(0.6 + 0.4*float64((i*7)%3)/2); p.Width <= 0 {
				bar.Style(s.Width(s.Percent(width * 100)))
			}
		}
		return col
	}
	width := p.Width
	if width <= 0 {
		width = 120
	}
	height := p.Height
	if height <= 0 {
		height = t.Text.Body.Size
	}
	return ui.Row().Style(s.Width(width), s.Height(height), s.Radius(t.Space.Px4), s.Background(t.Color.Bg.Sunken))
}

type KeyValueProps struct {
	Rows []KeyValueRow
	// LabelWidth is the label column. Zero uses the product's 120 DIP, wide
	// enough for the longest setting label.
	LabelWidth float32
}

type KeyValueRow struct {
	Key   string
	Value string
	// ValueColor tints the value; zero uses default text.
	ValueColor s.Color
}

// KeyValue is a property list for a settings card. The rows carry the same
// padding as SettingsRow, so the list lines up with the rows around it.
func KeyValue(p KeyValueProps) ui.Element {
	t := theme.T()
	labelWidth := p.LabelWidth
	if labelWidth <= 0 {
		labelWidth = 120
	}
	col := ui.Column().Style(s.Width(s.Fill))
	for i, row := range p.Rows {
		row := row
		if i > 0 {
			SettingsDivider()
		}
		line := ui.Row().Style(s.Align(s.Center), s.Gap(t.Space.Px12), s.Padding(SettingsRowPaddingY, SettingsRowPaddingX))
		line.Children(func() {
			comp.Text(comp.TextProps{Text: row.Key, Style: t.Text.Caption, Color: t.Color.Fg.Muted}).Style(s.Width(labelWidth))
			color := row.ValueColor
			if !color.IsSet() {
				color = t.Color.Fg.Default
			}
			comp.Text(comp.TextProps{Text: row.Value, Style: t.Text.Body, Color: color, Selectable: true}).Style(s.Grow(1))
		})
	}
	return col
}
