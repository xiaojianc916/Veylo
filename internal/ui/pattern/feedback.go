package pattern

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/locales"

	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/theme"
)

// EmptyStateProps configures EmptyState.
type EmptyStateProps struct {
	Icon        icon.Name
	Title       string
	Description string
	// Action builds an optional call to action.
	Action func()
}

// EmptyState fills a place with no content yet.
func EmptyState(c *ui.Context, p EmptyStateProps) ui.Element {
	t := theme.T(c)
	col := ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
		Gap(t.Space.Px8).Padding(t.Space.Px24)
	col.Children(func() {
		if p.Icon != "" {
			comp.Icon(c, comp.IconProps{Name: p.Icon, Size: t.Size.IconLG * 1.5, Color: t.Color.Fg.Subtle})
		}
		comp.Text(c, comp.TextProps{Text: p.Title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		if p.Description != "" {
			comp.Text(c, comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle}).MaxLines(3)
		}
		if p.Action != nil {
			p.Action()
		}
	})
	return col
}

// BannerProps configures Banner.
type BannerProps struct {
	Title string
	Text  string
	Tone  comp.Role
	// Action builds an optional button.
	Action func()
	// OnDismiss, when non-nil, shows a close button.
	OnDismiss func()
}

// Banner is an inline message about the current surface.
func Banner(c *ui.Context, p BannerProps) ui.Element {
	t := theme.T(c)
	role := comp.Role(p.Tone)
	var bg, fg ui.Color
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
	row := ui.Row(c).Gap(t.Space.Px12).AlignItems(ui.Center).
		Padding(t.Space.Px8, t.Space.Px12).Radius(t.Radius.Card).Background(bg)
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
			if p.Title != "" {
				comp.Text(c, comp.TextProps{Text: p.Title, Style: t.Text.BodyStrong, Color: fg})
			}
			if p.Text != "" {
				comp.Text(c, comp.TextProps{Text: p.Text, Style: t.Text.Caption, Color: fg}).MaxLines(3)
			}
		})
		if p.Action != nil {
			p.Action()
		}
		if p.OnDismiss != nil {
			btn := comp.IconButton(c, comp.IconButtonProps{Icon: icon.Close, Size: comp.SizeSM, A11yName: locales.DsDismiss(), Variant: comp.Ghost})
			if btn.Clicked() {
				p.OnDismiss()
			}
		}
	})
	return row
}

// SkeletonProps configures Skeleton.
type SkeletonProps struct {
	Width  float32
	Height float32
	Lines  int
}

// Skeleton is a placeholder shape shown while content loads.
func Skeleton(c *ui.Context, p SkeletonProps) ui.Element {
	t := theme.T(c)
	if p.Lines > 0 {
		col := ui.Column(c).Gap(t.Space.Px6)
		for i := 0; i < p.Lines; i++ {
			h := p.Height
			if h <= 0 {
				h = t.Text.Body.Size
			}
			bar := ui.Row(c).Height(h).Radius(t.Space.Px4).Background(t.Color.Bg.Sunken)
			if width := float32(0.6 + 0.4*float64((i*7)%3)/2); p.Width <= 0 {
				bar.WidthPercent(width * 100)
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
	return ui.Row(c).Width(width).Height(height).Radius(t.Space.Px4).
		Background(t.Color.Bg.Sunken)
}

// KeyValueProps configures KeyValue.
type KeyValueProps struct {
	Rows []KeyValueRow
	// LabelWidth is the label column. Zero uses the product's 120 DIP, wide
	// enough for the longest setting label.
	LabelWidth float32
}

// KeyValueRow is one label and value pair.
type KeyValueRow struct {
	Key   string
	Value string
	// ValueColor tints the value; zero uses default text.
	ValueColor ui.Color
}

// KeyValue is a property list for a settings card: one row per pair, the
// label in the muted caption role, the value beside it, and the inset rule
// between rows that every other settings card has. The rows carry the same
// padding as SettingsRow, so a list of properties lines up with the rows
// above and below it.
func KeyValue(c *ui.Context, p KeyValueProps) ui.Element {
	t := theme.T(c)
	labelWidth := p.LabelWidth
	if labelWidth <= 0 {
		labelWidth = 120
	}
	col := ui.Column(c).FillWidth()
	for i, row := range p.Rows {
		row := row
		if i > 0 {
			SettingsDivider(c)
		}
		line := ui.Row(c).AlignItems(ui.Center).Gap(t.Space.Px12).
			Padding(SettingsRowPaddingY, SettingsRowPaddingX)
		line.Children(func() {
			comp.Text(c, comp.TextProps{Text: row.Key, Style: t.Text.Caption, Color: t.Color.Fg.Muted}).Width(labelWidth)
			color := row.ValueColor
			if color == (ui.Color{}) {
				color = t.Color.Fg.Default
			}
			comp.Text(c, comp.TextProps{Text: row.Value, Style: t.Text.Body, Color: color, Selectable: true}).Grow(1)
		})
	}
	return col
}
