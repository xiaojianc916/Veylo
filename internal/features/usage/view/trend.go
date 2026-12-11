package view

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

// The daily token trend is drawn rather than placed: five dashed rungs, one
// monotone line per model, and a pointer column that reads the day's spend.
// The geometry follows the reference exactly — the first and last point sit
// just inside the plot's edges, so the axis dates line up with their points.

const (
	trendHeight = 180
	// axisInsetShare is the share of the width the first and last point leave
	// empty, so the end dates are not clipped by the card.
	axisInsetShare = 0.025
	// trendPadShare is the room above and below the line: 16 of the
	// reference's 240-unit viewBox.
	trendPadShare = 16.0 / 240.0
	// axisLabels is the most dates written on the axis before every fifth (or
	// seventh) is kept.
	axisLabels = 14
)

// seriesInk is the reference's rotating chart palette: blue, green, purple,
// red, orange, teal. It is chart ink, not a semantic role; the series have no
// right or wrong.
func seriesInk(index int) s.Color {
	inks := [6]s.Color{
		s.Hex("#4099ff"), s.Hex("#46bf72"), s.Hex("#7b5ce5"),
		s.Hex("#ff5c5c"), s.Hex("#ff8a30"), s.Hex("#42c8c8"),
	}
	return inks[index%len(inks)]
}

func (p *Page) trend(activity overview) {
	group(locales.UsageTrendTitle(), nil, func() {
		ui.Column().Style(s.Padding(14), s.Gap(12)).Children(func() {
			if len(activity.series) == 0 {
				comp.Text(comp.TextProps{
					Text: locales.UsageTrendEmpty(), Style: tText(12, 1.4), Color: theme.T().Color.Fg.Muted,
				})
				return
			}
			p.trendBody(activity.series)
		})
	})
}

func (p *Page) trendBody(series []modelSeries) {
	days := series[0].days
	ui.Column().Style(s.Gap(12)).Children(func() {
		trendLegend(series)
		// width is what the plot measured in its last paint. A pointer position
		// is in the plot's box, so the column it lands on needs the measured
		// width.
		var width float32
		frame := ui.Box().Style(s.Width(s.Fill), s.Height(trendHeight), s.Position(s.Relative))
		frame.Label(locales.UsageTrendTitle())
		frame.Draw(func(painter *ui.Painter, r ui.Rect) {
			width = r.W
			drawTrend(painter, r, series)
		})
		frame.OnPointerMove(func(x, _ float32) {
			if width <= 0 || len(days) == 0 {
				return
			}
			share := x / width
			within := (share - axisInsetShare) / (1 - axisInsetShare*2)
			index := int(math.Round(float64(within) * float64(len(days)-1)))
			index = max(0, min(len(days)-1, index))
			if p.Hover.Peek() != index {
				p.Hover.Set(index)
			}
		})
		frame.OnHover(func(in bool) {
			if !in && p.Hover.Peek() != -1 {
				p.Hover.Set(-1)
			}
		})
		frame.Children(func() {
			p.trendOverlay(series, days)
		})
		p.trendAxis(days)
	})
}

func (p *Page) trendOverlay(series []modelSeries, days []activityDay) {
	overlay := ui.Box().IgnoreInput(true).Style(
		s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
	)
	overlay.Children(func() {
		ui.Dynamic(func() {
			index := p.Hover.Get()
			if index < 0 || index >= len(days) {
				return
			}
			t := theme.T()
			anchor := float32(xShare(index, len(days)) * 100)
			busiest := busiestOf(seriesDays(series))
			spend := spendOf(series, index)
			if len(spend) > 0 {
				guide := ui.Box().Style(
					s.Position(s.Absolute), s.Left(s.Percent(anchor)),
					s.Top(s.Percent(trendPadShare*100)), s.Bottom(s.Percent(trendPadShare*100)),
					s.Width(1), s.TranslatePercent(-50, 0),
				)
				guide.Draw(func(painter *ui.Painter, r ui.Rect) {
					path := &ui.Path{}
					path.MoveTo(r.X+0.5, r.Y)
					path.LineTo(r.X+0.5, r.Y+r.H)
					path.Dash(0, 3, 3)
					painter.StrokePath(path, 1, ruleColor(t))
				})
			}
			for lineIndex, line := range series {
				count := 0
				if index < len(line.days) {
					count = line.days[index].count
				}
				topShare := trendPadShare + (1-yShare(count, busiest))*(1-2*trendPadShare)
				ui.Box().Style(
					s.Position(s.Absolute), s.Left(s.Percent(anchor)),
					s.Top(s.Percent(topShare*100)),
					s.Width(9), s.Height(9), s.Radius(t.Radius.Pill),
					s.Background(seriesInk(lineIndex)), s.TranslatePercent(-50, -50),
				)
			}
			if len(spend) > 0 {
				trendHint(spend, anchor)
			}
		})
	})
}

type spendRow struct {
	ink    int
	label  string
	tokens int
}

// spendOf keeps the series that really spent that day. It is both what the
// bubble lists and whether the guide is drawn: a line pointing at an empty
// day has nothing to read.
func spendOf(series []modelSeries, index int) []spendRow {
	rows := make([]spendRow, 0, len(series))
	for lineIndex, line := range series {
		if index >= len(line.days) || line.days[index].count <= 0 {
			continue
		}
		rows = append(rows, spendRow{
			ink: lineIndex, label: line.label, tokens: line.days[index].count,
		})
	}
	return rows
}

// trendHint is the floating reading for the hovered column. Its center is
// clamped to the middle of the card so a bubble on the first or last column is
// not cut by the card's clipped edge.
func trendHint(rows []spendRow, anchor float32) {
	t := theme.T()
	surface, ink := tooltipFaces(t)
	hint := ui.Column().Style(
		s.Position(s.Absolute), s.Top(0),
		s.Left(s.Percent(clampFloat(anchor, 28, 72))),
		s.TranslatePercent(-50, 0),
		s.MaxWidth(352), s.Padding(6, 10), s.Gap(4), s.Radius(6),
		s.Background(surface),
	)
	hint.Children(func() {
		for _, row := range rows {
			line := ui.Row().Style(s.Align(s.Center), s.Gap(8))
			line.Children(func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(seriesInk(row.ink)))
				comp.Text(comp.TextProps{
					Text: row.label, Style: tText(12, 1.2), Color: ink,
				}).Style(s.Grow(1), s.MaxLines(2))
				comp.Text(comp.TextProps{
					Text:  locales.UsageHintTokens(formatTokens(row.tokens)),
					Style: tText(12, 1.2), Color: ink,
				}).Style(s.NoWrap(true), s.FontFeatures("tnum"))
			})
		}
	})
}

// drawTrend paints the grid and every series into the plot's box.
func drawTrend(painter *ui.Painter, r ui.Rect, series []modelSeries) {
	t := theme.T()
	pad := r.H * trendPadShare
	for rung := 0; rung <= 4; rung++ {
		y := r.Y + r.H - pad - (float32(rung)/4)*(r.H-2*pad)
		path := &ui.Path{}
		path.MoveTo(r.X, y)
		path.LineTo(r.X+r.W, y)
		path.Dash(0, 3, 3)
		painter.StrokePath(path, 1, ruleColor(t))
	}
	busiest := busiestOf(seriesDays(series))
	for index, line := range series {
		xs := make([]float32, len(line.days))
		ys := make([]float32, len(line.days))
		for point, day := range line.days {
			xs[point] = xShare(point, len(line.days))
			ys[point] = yShare(day.count, busiest)
		}
		painter.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 2, seriesInk(index))
	}
}

func (p *Page) trendAxis(days []activityDay) {
	t := theme.T()
	marked := labelledColumns(len(days))
	axis := ui.Box().Style(s.Position(s.Relative), s.Width(s.Fill), s.Height(16))
	axis.Children(func() {
		for index, day := range days {
			if !marked[index] {
				continue
			}
			label := ui.Row().Style(
				s.Position(s.Absolute), s.Left(s.Percent(float32(xShare(index, len(days))*100))),
				s.Top(0), s.Height(16), s.TranslatePercent(-50, 0),
			)
			label.Children(func() {
				comp.Text(comp.TextProps{
					Text: formatAxisDate(day.date), Style: tText(11, 1.45), Color: t.Color.Fg.Muted,
				}).Style(s.NoWrap(true))
			})
		}
	})
}

func trendLegend(series []modelSeries) {
	t := theme.T()
	row := ui.Row().Style(s.Wrap(true), s.GapY(4), s.GapX(12))
	row.Children(func() {
		for index, line := range series {
			item := ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MinWidth(0))
			item.Children(func() {
				ui.Box().Style(s.Width(10), s.Height(10), s.Radius(3), s.Background(seriesInk(index)))
				comp.Text(comp.TextProps{
					Text: line.label, Style: tText(12, 1.2), Color: t.Color.Fg.Default,
				}).Style(s.MinWidth(0))
			})
		}
	})
}

func seriesDays(series []modelSeries) []activityDay {
	days := make([]activityDay, 0, len(series)*7)
	for _, line := range series {
		days = append(days, line.days...)
	}
	return days
}

// xShare is a point's horizontal fraction: the first and last points sit just
// inside the edges and the rest divide the span evenly. It is not the cell
// center: half a cell changes with the window, so 7 days and 30 days would read
// as two different charts.
func xShare(index, count int) float32 {
	span := float32(1 - axisInsetShare*2)
	share := float32(0.5)
	if count > 1 {
		share = float32(index) / float32(count-1)
	}
	return axisInsetShare + span*share
}

// yShare is a value's fraction up the plot, zero at the bottom.
func yShare(count, busiest int) float32 {
	if busiest <= 0 {
		return 0
	}
	return float32(count) / float32(busiest)
}

// labelledColumns keeps every label up to two weeks, then every fifth (or
// seventh past 45 days), always including the ends. The step is fixed rather
// than recomputed, so switching between 7 and 30 days keeps the ticks where
// they were.
func labelledColumns(count int) map[int]bool {
	marked := make(map[int]bool, count)
	if count <= axisLabels {
		for index := 0; index < count; index++ {
			marked[index] = true
		}
		return marked
	}
	every := 5
	if count > 45 {
		every = 7
	}
	for index := 0; index < count; index++ {
		if index == 0 || index == count-1 || index%every == 0 {
			marked[index] = true
		}
	}
	return marked
}

func clampFloat(v, lo, hi float32) float32 {
	return max(lo, min(hi, v))
}

// tText is a one-off typographic role for the chart's small labels, which are
// smaller than the interface's caption and use the interface family.
func tText(size, lineHeight float32) token.TextStyle {
	return token.TextStyle{Size: size, LineHeight: lineHeight, Weight: 400, Family: token.UIFont}
}
