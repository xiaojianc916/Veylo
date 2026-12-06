// Package view renders the usage page and the status bar badge. It is a pure
// function of copied data, so a frame never queries the database.
package view

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"poietica/internal/contract"
	"poietica/internal/locales"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/pattern"
	"poietica/internal/ui/theme"
)

// Column widths of the usage tables.
const (
	dayCol   float32 = 120
	numCol   float32 = 100
	callsCol float32 = 80
)

// Day is one row of the daily table.
type Day struct {
	Label      string
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
	Calls      int
	Cost       float64
}

// Model is one row of the model table.
type Model struct {
	Name   string
	Input  int
	Output int
	Calls  int
	Cost   float64
}

// PageData is the usage page's data.
type PageData struct {
	Input, Output, CacheRead, CacheWrite int
	Calls, Days                          int
	Cost                                 float64
	Daily                                []Day
	Models                               []Model
	Updated                              string
}

// Page renders the usage page.
type Page struct {
	Data      PageData
	OnRefresh func()
}

// View builds the page. It is the settings page frame, so the usage page lines up
// with the rest of settings.
func (p *Page) View(c *ui.Context) {
	t := theme.T(c)
	pattern.SettingsPage(c, pattern.SettingsPageProps{
		Title:       locales.UsageTitle(),
		Description: locales.UsageSubtitle(p.Data.Days),
		Action: func() {
			refresh := comp.Button(c, comp.ButtonProps{Label: locales.UsageRefresh(), Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM})
			if refresh.Clicked() && p.OnRefresh != nil {
				p.OnRefresh()
			}
		},
		Body: func() {
			_ = t
			p.Body(c)
		},
	})
}

// Body renders the stats and tables without the page frame, so the settings
// usage section can embed them in its own column.
func (p *Page) Body(c *ui.Context) {
	t := theme.T(c)
	if p.Data.Calls == 0 {
		pattern.SettingsSection(c, pattern.SettingsSectionProps{Build: func() {
			pattern.EmptyState(c, pattern.EmptyStateProps{
				Icon: icon.Chart, Title: locales.UsageEmptyTitle(),
				Description: locales.UsageEmptyDescription(),
			})
		}})
		return
	}
	pattern.SettingsCard(c, func() {
		ui.Row(c).Gap(t.Space.Px16).Wrap().Padding(pattern.SettingsRowPaddingY, pattern.SettingsRowPaddingX).Children(func() {
			stat(c, locales.UsageInputTokens(), formatTokens(p.Data.Input))
			stat(c, locales.UsageOutputTokens(), formatTokens(p.Data.Output))
			stat(c, locales.UsageCalls(), formatTokens(p.Data.Calls))
			if p.Data.Cost > 0 {
				stat(c, locales.UsageCost(), fmt.Sprintf("%.2f", p.Data.Cost))
			}
		})
		pattern.SettingsDivider(c)
		table(c, locales.UsageByDate(), func() {
			tableHeader(c, locales.UsageDate(), locales.UsageInput(), locales.UsageOutput(), locales.UsageCacheRead(), locales.UsageCount(), locales.UsageCostColumn())
			for _, day := range p.Data.Daily {
				row := ui.Row(c).Gap(t.Space.Px8).Padding(t.Space.Px6, pattern.SettingsRowPaddingX)
				row.Children(func() {
					cell(c, day.Label, dayCol, ui.Start)
					cell(c, formatTokens(day.Input), numCol, ui.End)
					cell(c, formatTokens(day.Output), numCol, ui.End)
					cell(c, formatTokens(day.CacheRead), numCol, ui.End)
					cell(c, formatTokens(day.Calls), callsCol, ui.End)
					cell(c, formatCost(day.Cost), numCol, ui.End)
				})
			}
		})
		if len(p.Data.Models) > 0 {
			pattern.SettingsDivider(c)
			table(c, locales.UsageByModel(), func() {
				for i, model := range p.Data.Models {
					if i > 0 {
						pattern.SettingsDivider(c)
					}
					row := ui.Row(c).Gap(t.Space.Px8).Padding(t.Space.Px6, pattern.SettingsRowPaddingX).AlignItems(ui.Center)
					row.Children(func() {
						cell(c, model.Name, 0, ui.Start)
						ui.Spacer(c)
						comp.Text(c, comp.TextProps{
							Text: fmt.Sprintf("%s in · %s out · %s calls%s",
								formatTokens(model.Input), formatTokens(model.Output),
								formatTokens(model.Calls), costSuffix(model.Cost)),
							Style: t.Text.Caption, Color: t.Color.Fg.Muted,
						})
					})
				}
			})
		}
	})
}

func statCard(c *ui.Context, label, value string) {
	t := theme.T(c)
	card := ui.Column(c).Background(t.Color.Bg.Surface).Radius(t.Radius.Card).
		Padding(t.Space.Px16).Gap(t.Space.Px2).Border(t.Border.Default, t.Color.Border.Default).
		MinWidth(160)
	card.Children(func() {
		comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		comp.Text(c, comp.TextProps{Text: value, Style: t.Text.Heading, Color: t.Color.Fg.Default})
	})
}

// stat is one inline statistic of the summary row.
func stat(c *ui.Context, label, value string) {
	t := theme.T(c)
	ui.Column(c).Gap(t.Space.Px2).Children(func() {
		comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		comp.Text(c, comp.TextProps{Text: value, Style: t.Text.Title, Color: t.Color.Fg.Default})
	})
}

// table is one titled block of the usage card: a small label, then its rows.
func table(c *ui.Context, title string, build func()) {
	t := theme.T(c)
	ui.Column(c).Padding(t.Space.Px8, 0, t.Space.Px4, 0).Gap(t.Space.Px2).Children(func() {
		comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Caption, Color: t.Color.Fg.Muted}).
			FontSize(11).FontWeight(600).Padding(t.Space.Px6, pattern.SettingsRowPaddingX)
		build()
	})
}

func tableHeader(c *ui.Context, labels ...string) {
	t := theme.T(c)
	widths := []float32{dayCol, numCol, numCol, numCol, callsCol, numCol}
	row := ui.Row(c).Gap(t.Space.Px8).Padding(0, t.Space.Px8)
	row.Children(func() {
		for i, label := range labels {
			width := float32(0)
			if i < len(widths) {
				width = widths[i]
			}
			comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Caption, Color: t.Color.Fg.Subtle}).
				Width(width)
		}
	})
}

func cell(c *ui.Context, text string, width float32, align ui.Align) {
	t := theme.T(c)
	e := comp.Text(c, comp.TextProps{Text: text, Style: t.Text.Body, Color: t.Color.Fg.Default})
	if width > 0 {
		e = e.Width(width)
	}
	e.TextAlign(align)
}

// StatusBadge is the status bar's today total.
type StatusBadge struct {
	Tokens  contract.TokenUsage
	OnClick func()
}

// View builds the badge.
func (b *StatusBadge) View(c *ui.Context) ui.Element {
	t := theme.T(c)
	label := locales.UsageTodayBadge(formatTokens(b.Tokens.InputTokens + b.Tokens.OutputTokens))
	btn := ui.ButtonBase(c).Height(t.Size.HitTarget).Padding(0, t.Space.Px6).
		Radius(t.Space.Px4).Label(label)
	btn.Children(func() {
		comp.Icon(c, comp.IconProps{Name: icon.Chart, Size: t.Size.IconSM})
		comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
	})
	if btn.Hovered() {
		btn.Background(t.Color.State.Hover)
	}
	if btn.Clicked() && b.OnClick != nil {
		b.OnClick()
	}
	return btn
}

func formatTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func formatCost(c float64) string {
	if c <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.2f", c)
}

func costSuffix(c float64) string {
	if c <= 0 {
		return ""
	}
	return fmt.Sprintf(" · %.2f", c)
}
