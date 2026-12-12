package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

func (p *Page) heatmap(activity overview) {
	group(locales.UsageHeatmapTitle(), nil, func() {
		ui.Column().Style(s.Padding(14), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Gap(10)).Children(func() {
				p.heatGrid(activity.heat)
				heatLegend()
			})
		})
	})
}

func (p *Page) heatGrid(days []activityDay) {
	t := theme.T()
	colors := heatColors(t)
	busiest := busiestOf(days)
	grid := ui.Box().Style(
		s.Width(s.Fill),
		s.Columns(s.Repeat(heatmapWeeks, s.Fr(1))),
		s.Rows(s.Repeat(7, s.FitContent())),
		s.Gap(3),
	)
	grid.Children(func() {
		for index, day := range days {
			cell := ui.Box().Style(
				s.ColumnStart(index/7+1), s.RowStart(index%7+1),
				s.AspectRatio(1), s.Radius(2),
				s.Background(colors[levelOf(day.count, busiest)]),
			)
			if day.count > 0 {
				heatTip(cell, day)
			}
		}
	})
}

func heatTip(cell ui.Element, day activityDay) {
	hint := heatHint(day)
	ui.TooltipBase(cell, hint, func(tip ui.Element) {
		t := theme.T()
		surface, ink := tooltipFaces(t)
		tip.Style(s.Padding(6, 12), s.Radius(6), s.Background(surface))
		tip.Children(func() {
			comp.Text(comp.TextProps{
				Text: hint, Color: ink,
				Style: token.TextStyle{Size: 12, LineHeight: 1.4, Weight: 400, Family: token.UIFont},
			})
		})
	})
}

func heatHint(day activityDay) string {
	date := formatHeatDate(day.date)
	return locales.UsageHeatTooltip(date, formatTokens(day.count))
}

func heatLegend() {
	t := theme.T()
	colors := heatColors(t)
	row := ui.Row().Style(s.Align(s.Center), s.Gap(4), s.PaddingLeft(3))
	row.Children(func() {
		comp.Text(comp.TextProps{
			Text: locales.UsageHeatLess(), Style: t.Text.Caption, Color: t.Color.Fg.Muted,
		})
		for _, color := range colors {
			ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2), s.Background(color))
		}
		comp.Text(comp.TextProps{
			Text: locales.UsageHeatMore(), Style: t.Text.Caption, Color: t.Color.Fg.Muted,
		})
	})
}

func heatColors(t *token.Set) [5]s.Color {
	base := ruleColor(t)
	if t.Appearance != token.Dark {
		base = s.Hex("#f5f5f5")
	}
	info := infoBlue(t)
	return [5]s.Color{
		base,
		base.Mix(info, 0.30),
		base.Mix(info, 0.55),
		base.Mix(info, 0.78),
		info,
	}
}

func infoBlue(t *token.Set) s.Color {
	if t.Appearance == token.Dark {
		return s.Hex("#5e9fe8")
	}
	return s.Hex("#006edc")
}
