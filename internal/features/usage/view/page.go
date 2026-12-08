// Package view renders the usage page and the status bar badge. It draws the
// data the page's signal carries, so a frame never queries the database.
package view

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

const (
	dayCol   float32 = 120
	numCol   float32 = 100
	callsCol float32 = 80
)

type Day struct {
	Label      string
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
	Calls      int
	Cost       float64
}

type Model struct {
	Name   string
	Input  int
	Output int
	Calls  int
	Cost   float64
}

type PageData struct {
	Input, Output, CacheRead, CacheWrite int
	Calls, Days                          int
	Cost                                 float64
	Daily                                []Day
	Models                               []Model
	Updated                              string
}

// Page is the usage page. Data is the app-owned signal: the loader builds a
// PageData off the UI thread and sets it there, and the tables follow.
type Page struct {
	Data      *ui.Signal[PageData]
	OnRefresh func()
}

// NewPage returns the page with its data signal made.
func NewPage(data PageData) *Page {
	p := &Page{Data: ui.NewSignalFunc(data, nil)}
	return p
}

// ensure makes the data signal a zero Page lacks, so a struct literal works as
// well as NewPage.
func (p *Page) ensure() {
	if p.Data == nil {
		p.Data = ui.NewSignalFunc(PageData{}, nil)
	}
}

// View uses the settings page frame so the usage page lines up with the rest of
// settings.
func (p *Page) View() {
	p.ensure()
	pattern.SettingsPage(pattern.SettingsPageProps{
		Title: locales.UsageTitle(),
		// The window size is a constant of the page, not of its data: read it
		// once, so a refresh does not remount the frame.
		Description: locales.UsageSubtitle(p.Data.Peek().Days),
		Action: func() {
			refresh := comp.Button(comp.ButtonProps{Label: locales.UsageRefresh(), Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM})
			refresh.OnClick(func() {
				if p.OnRefresh != nil {
					p.OnRefresh()
				}
			})
		},
		Body: p.Body,
	})
}

// Body renders the stats and tables without the page frame, so the settings
// usage section can embed them in its own column.
func (p *Page) Body() {
	p.ensure()
	ui.Dynamic(func() {
		p.body(p.Data.Get())
	})
}

func (p *Page) body(data PageData) {
	t := theme.T()
	if data.Calls == 0 {
		pattern.SettingsSection(pattern.SettingsSectionProps{Build: func() {
			pattern.EmptyState(pattern.EmptyStateProps{
				Icon: icon.Chart, Title: locales.UsageEmptyTitle(),
				Description: locales.UsageEmptyDescription(),
			})
		}})
		return
	}
	pattern.SettingsCard(func() {
		ui.Row().Style(s.Gap(t.Space.Px16), s.Wrap(true), s.Padding(pattern.SettingsRowPaddingY, pattern.SettingsRowPaddingX)).Children(func() {
			stat(locales.UsageInputTokens(), formatTokens(data.Input))
			stat(locales.UsageOutputTokens(), formatTokens(data.Output))
			stat(locales.UsageCalls(), formatTokens(data.Calls))
			if data.Cost > 0 {
				stat(locales.UsageCost(), fmt.Sprintf("%.2f", data.Cost))
			}
		})
		pattern.SettingsDivider()
		table(locales.UsageByDate(), func() {
			tableHeader(locales.UsageDate(), locales.UsageInput(), locales.UsageOutput(), locales.UsageCacheRead(), locales.UsageCount(), locales.UsageCostColumn())
			for _, day := range data.Daily {
				// Panels keep values written once, and the card is made anew
				// whenever the data signal changes, so a plain row is enough.
				day := day
				row := ui.Row().Style(s.Gap(t.Space.Px8), s.Padding(t.Space.Px6, pattern.SettingsRowPaddingX))
				row.Children(func() {
					cell(day.Label, dayCol, s.Start)
					cell(formatTokens(day.Input), numCol, s.End)
					cell(formatTokens(day.Output), numCol, s.End)
					cell(formatTokens(day.CacheRead), numCol, s.End)
					cell(formatTokens(day.Calls), callsCol, s.End)
					cell(formatCost(day.Cost), numCol, s.End)
				})
			}
		})
		if len(data.Models) > 0 {
			pattern.SettingsDivider()
			table(locales.UsageByModel(), func() {
				for i, model := range data.Models {
					model := model
					if i > 0 {
						pattern.SettingsDivider()
					}
					row := ui.Row().Style(s.Gap(t.Space.Px8), s.Padding(t.Space.Px6, pattern.SettingsRowPaddingX), s.Align(s.Center))
					row.Children(func() {
						cell(model.Name, 0, s.Start)
						ui.Spacer()
						comp.Text(comp.TextProps{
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

func stat(label, value string) {
	t := theme.T()
	ui.Column().Style(s.Gap(t.Space.Px2)).Children(func() {
		comp.Text(comp.TextProps{Text: label, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		comp.Text(comp.TextProps{Text: value, Style: t.Text.Title, Color: t.Color.Fg.Default})
	})
}

func table(title string, build func()) {
	t := theme.T()
	ui.Column().Style(s.Padding(t.Space.Px8, 0, t.Space.Px4, 0), s.Gap(t.Space.Px2)).Children(func() {
		comp.Text(comp.TextProps{Text: title, Style: t.Text.Caption, Color: t.Color.Fg.Muted}).
			Style(s.FontSize(11), s.FontWeight(600), s.Padding(t.Space.Px6, pattern.SettingsRowPaddingX))
		build()
	})
}

func tableHeader(labels ...string) {
	t := theme.T()
	widths := []float32{dayCol, numCol, numCol, numCol, callsCol, numCol}
	row := ui.Row().Style(s.Gap(t.Space.Px8), s.Padding(0, t.Space.Px8))
	row.Children(func() {
		for i, label := range labels {
			width := float32(0)
			if i < len(widths) {
				width = widths[i]
			}
			comp.Text(comp.TextProps{Text: label, Style: t.Text.Caption, Color: t.Color.Fg.Subtle}).
				Style(s.Width(width))
		}
	})
}

func cell(text string, width float32, align s.Alignment) {
	t := theme.T()
	e := comp.Text(comp.TextProps{Text: text, Style: t.Text.Body, Color: t.Color.Fg.Default})
	if width > 0 {
		e = e.Style(s.Width(width))
	}
	e.Style(s.TextAlign(align))
}

// StatusBadge is the status bar's today total. Tokens is the app-owned signal:
// the usage module publishes each recorded turn to it.
type StatusBadge struct {
	Tokens  *ui.Signal[contract.TokenUsage]
	OnClick func()
}

func (b *StatusBadge) View() ui.Element {
	t := theme.T()
	if b.Tokens == nil {
		b.Tokens = ui.NewSignal(contract.TokenUsage{})
	}
	tokens := b.Tokens
	badge := ui.ButtonBase().Style(s.Height(t.Size.HitTarget), s.Padding(0, t.Space.Px6), s.Radius(t.Space.Px4),
		s.TextColor(t.Color.Fg.Muted),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.Pressed(s.Background(t.Color.State.Pressed)),
	)
	badge.Children(func() {
		comp.Icon(comp.IconProps{Name: icon.Chart, Size: t.Size.IconSM})
		ui.Dynamic(func() {
			comp.Text(comp.TextProps{Text: badgeLabel(tokens.Get()), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		})
	})
	badge.Label(func() string { return badgeLabel(tokens.Get()) })
	if b.OnClick != nil {
		badge.OnClick(b.OnClick)
	}
	return badge
}

// badgeLabel reads the total in a binding, so the accessible name and the text
// follow it.
func badgeLabel(usage contract.TokenUsage) string {
	return locales.UsageTodayBadge(formatTokens(usage.InputTokens + usage.OutputTokens))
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
