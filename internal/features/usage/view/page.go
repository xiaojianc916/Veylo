// Package view renders the usage page and the status bar badge. It is a pure
// function of copied data, so a frame never queries the database.
package view

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"poietica/internal/contract"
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

// View builds the page.
func (p *Page) View(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Children(func() {
		header := ui.Row(c).Padding(t.Space.Px16, t.Space.Px24).Gap(t.Space.Px8).AlignItems(ui.Center)
		header.Children(func() {
			ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
				comp.Text(c, comp.TextProps{Text: "用量", Style: t.Text.Heading, Color: t.Color.Fg.Default})
				comp.Text(c, comp.TextProps{
					Text:  fmt.Sprintf("最近 %d 天的 token 用量，按结束的 Turn 记录", p.Data.Days),
					Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
			})
			refresh := comp.Button(c, comp.ButtonProps{Label: "刷新", Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM})
			if refresh.Clicked() && p.OnRefresh != nil {
				p.OnRefresh()
			}
		})
		if p.Data.Calls == 0 {
			pattern.EmptyState(c, pattern.EmptyStateProps{
				Icon: icon.Chart, Title: "暂无用量",
				Description: "在新对话里发送一条消息，Turn 结束后就会在这里与状态栏显示。",
			})
			return
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(900).Margin(0, ui.Auto).
				Padding(0, t.Space.Px24, t.Space.Px24, t.Space.Px24).Gap(t.Space.Px16).Children(func() {
				ui.Row(c).Gap(t.Space.Px12).Wrap().Children(func() {
					statCard(c, "输入 tokens", formatTokens(p.Data.Input))
					statCard(c, "输出 tokens", formatTokens(p.Data.Output))
					statCard(c, "模型调用", formatTokens(p.Data.Calls))
					if p.Data.Cost > 0 {
						statCard(c, "费用", fmt.Sprintf("%.2f", p.Data.Cost))
					}
				})
				pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: "按日期"})
				tableHeader(c, "日期", "输入", "输出", "缓存读", "次数", "费用")
				for _, day := range p.Data.Daily {
					row := ui.Row(c).Gap(t.Space.Px8).Padding(t.Space.Px4, t.Space.Px8)
					row.Children(func() {
						cell(c, day.Label, dayCol, ui.Start)
						cell(c, formatTokens(day.Input), numCol, ui.End)
						cell(c, formatTokens(day.Output), numCol, ui.End)
						cell(c, formatTokens(day.CacheRead), numCol, ui.End)
						cell(c, formatTokens(day.Calls), callsCol, ui.End)
						cell(c, formatCost(day.Cost), numCol, ui.End)
					})
				}
				if len(p.Data.Models) > 0 {
					pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: "按模型"})
					for _, model := range p.Data.Models {
						row := ui.Row(c).Gap(t.Space.Px8).Padding(t.Space.Px4, t.Space.Px8).AlignItems(ui.Center)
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
				}
			})
		})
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
	label := "今日 " + formatTokens(b.Tokens.InputTokens+b.Tokens.OutputTokens) + " tokens"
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
