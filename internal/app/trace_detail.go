package app

// The event inspector beside the trajectory ledger ports deepseek-harness's
// 事件详情 panel: a 42 DIP title row, a 34 DIP tab strip, the 概述 fields on a
// 94 DIP label column, the 预览 quote and the 请求计时 rows. Geometry and type
// follow dsh-client-ui-trajectory's TrajectoryTable.module.css.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

const (
	traceTabOverview = "overview"
	traceTabPreview  = "preview"
	traceTabRaw      = "raw"

	traceDetailHeaderHeight = 42
	traceDetailTabsHeight   = 34
	traceDetailFieldHeight  = 22
	traceDetailLabelWidth   = 94
	traceSectionHeight      = 24
)

// traceDetails draws the inspector for one selected record. The aside keeps
// the harness's clamp(320px, 38%, 440px) width beside the ledger.
func (a *App) traceDetails(c traceColors, t *token.Set, led traceLedger, source int, bottomPad float32) {
	row := led.rows[source]
	aside := ui.Column().Style(
		s.Width(s.Percent(38)), s.MinWidth(320), s.MaxWidth(440), s.NoShrink(true),
		s.Height(s.Fill), s.Background(t.Color.Bg.Canvas),
		s.BorderWidth(0, 0, 0, 0.5), s.BorderColor(c.line2),
	)
	aside.Children(func() {
		a.traceDetailHeader(c, t, row)
		a.traceDetailTabs(c, t, row)
		a.traceDetailBody(c, t, led, row, bottomPad)
	})
}

// traceDetailHeader is the 42 DIP title row: the kind tag, the turn/step
// location in the code face, and the close button.
func (a *App) traceDetailHeader(c traceColors, t *token.Set, row traceRow) {
	header := ui.Row().Style(
		s.Width(s.Fill), s.Height(traceDetailHeaderHeight), s.Padding(0, 8, 0, 12),
		s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 0.5, 0), s.BorderColor(c.line2),
	)
	header.Children(func() {
		fg, bg, label := c.tag(row.kind)
		tag := ui.Row().Style(
			s.Height(traceTagHeight), s.Padding(0, 5), s.Radius(4),
			s.Background(bg), s.Align(s.Center), s.NoShrink(true),
		)
		tag.Children(func() {
			traceText(label, 10, s.Weight(650), 1.6, fg, false, 1).Style(s.LetterSpacing(0.35))
		})
		traceText(traceLocation(row), 11, s.Weight(400), 16.0/11.0, c.tertiary, true, 1).
			Style(s.Grow(1), s.Overflow(s.Clip))
		closeBtn := ui.ButtonBase().Style(
			s.Width(28), s.Height(28), s.Radius(t.Radius.Control), s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(c.secondary),
			s.Hover(s.Background(t.Color.State.Hover), s.TextColor(c.primary)),
		).Label(locales.WbTraceCloseDetails())
		closeBtn.OnClick(func() { a.traceSel.Set(-1) })
		closeBtn.Children(func() {
			traceText("×", 18, s.Weight(400), 1, c.secondary, false, 1)
		})
	})
}

// traceDetailTabs is the harness's 34 DIP tab strip: 概述 / 预览 / 原始内容,
// with the active tab in the business blue and a 2 DIP bar under it.
func (a *App) traceDetailTabs(c traceColors, t *token.Set, row traceRow) {
	strip := ui.Row().Style(
		s.Width(s.Fill), s.Height(traceDetailTabsHeight), s.Padding(0, 8),
		s.Gap(1), s.BorderWidth(0, 0, 0.5, 0), s.BorderColor(c.line2), s.Overflow(s.Clip),
	)
	strip.Children(func() {
		ui.Dynamic(func() {
			active := a.traceTab.Get()
			for _, tab := range []struct{ id, label string }{
				{traceTabOverview, locales.WbTraceTabSummary()},
				{traceTabPreview, locales.WbTraceTabPreview()},
				{traceTabRaw, locales.WbTraceTabRaw()},
			} {
				isActive := active == tab.id
				color := c.tertiary
				if isActive {
					color = c.business
				}
				btn := ui.ButtonBase().Style(
					s.Height(traceDetailTabsHeight), s.Padding(0, 9), s.Position(s.Relative),
					s.TextColor(color),
					s.Hover(s.Background(t.Color.State.Hover), s.TextColor(c.primary)),
				).Label(tab.label)
				id := tab.id
				btn.OnClick(func() { a.traceTab.Set(id) })
				btn.Children(func() {
					traceText(tab.label, 13, s.Weight(400), 1.5, color, false, 1)
					if isActive {
						ui.Box().Style(
							s.Position(s.Absolute), s.Left(9), s.Right(9), s.Bottom(0),
							s.Height(2), s.Radius(1), s.Background(c.business),
						)
					}
				})
			}
		})
	})
}

// traceDetailBody is the scrolling tab panel. The overview and preview keep
// the composer's clearance at the bottom, as the ledger does.
func (a *App) traceDetailBody(c traceColors, t *token.Set, led traceLedger, row traceRow, bottomPad float32) {
	scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(s.Fill))
	scroll.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingBottom(bottomPad)).Children(func() {
			ui.Dynamic(func() {
				switch a.traceTab.Get() {
				case traceTabPreview:
					a.traceDetailPreview(c, t, led, row)
				case traceTabRaw:
					a.traceDetailRaw(c, t, row)
				default:
					a.traceDetailOverview(c, t, led, row)
				}
			})
		})
	})
}

// traceDetailOverview is the summary tab: the field rows, then the preview and
// timing sections.
func (a *App) traceDetailOverview(c traceColors, t *token.Set, led traceLedger, row traceRow) {
	detail := row.detail
	if detail == nil {
		detail = &traceDetail{startedAt: row.start, completedAt: row.end}
	}
	fields := ui.Column().Style(s.Width(s.Fill), s.Padding(8, 0, 8, 0))
	fields.Children(func() {
		if row.requestNo > 0 {
			a.traceSourceField(c, row.requestNo)
		} else {
			_, _, label := c.tag(row.kind)
			a.traceField(c, locales.WbTraceDetailSource(), false, func() {
				traceText(label, 13, s.Weight(400), 1.5, c.primary, false, 1).Style(s.Grow(1))
			})
		}
		a.traceField(c, locales.WbTraceDetailStatus(), false, func() {
			color := c.primary
			if detail.status == "failed" {
				color = c.error
			}
			traceText(traceStatusText(detail.status), 13, s.Weight(400), 1.5, color, false, 1).
				Style(s.Grow(1))
		})
		switch row.kind {
		case traceMessage:
			total := "—"
			if detail.usageReported {
				total = locales.WbTraceUnitTokens(fmt.Sprint(detail.usage.OutputTokens))
			}
			a.traceField(c, locales.WbTraceDetailToken(), false, func() {
				traceText(total, 13, s.Weight(400), 1.5, c.primary, false, 1).Style(s.Grow(1))
			})
			if detail.usage.ReasoningTokens > 0 {
				reasoning := detail.usage.ReasoningTokens
				a.traceField(c, locales.WbTraceDetailReasoning(), true, func() {
					traceText(locales.WbTraceUnitTokens(fmt.Sprint(reasoning)), 13, s.Weight(400), 1.5, c.primary, false, 1).
						Style(s.Grow(1))
				})
				content := max(0, detail.usage.OutputTokens-reasoning)
				a.traceField(c, locales.WbTraceDetailContent(), true, func() {
					traceText(locales.WbTraceUnitTokens(fmt.Sprint(content)), 13, s.Weight(400), 1.5, c.primary, false, 1).
						Style(s.Grow(1))
				})
			}
		case traceUser, traceContext:
			start, end := detail.startedAt, detail.completedAt
			if start.IsZero() {
				start = row.start
			}
			if end.IsZero() {
				end = row.end
			}
			a.traceField(c, locales.WbTraceDuration(), false, func() {
				traceText(traceDurationText(end.Sub(start)), 13, s.Weight(400), 1.5, c.primary, false, 1).
					Style(s.Grow(1))
			})
		case traceSystem:
			at := row.start
			a.traceField(c, locales.WbTraceDetailTime(), false, func() {
				traceText(traceTimeText(at), 13, s.Weight(400), 1.5, c.primary, false, 1).Style(s.Grow(1))
			})
		}
	})

	switch row.kind {
	case traceMessage:
		if detail.thinking != "" || detail.output != "" || len(detail.callRows) > 0 {
			a.traceOverviewSection(c, t, locales.WbTraceTabPreview(), func() {
				a.traceTab.Set(traceTabPreview)
			}, func() {
				a.traceMessagePreview(c, t, led, row)
			})
		}
		a.traceOverviewSection(c, t, locales.WbTraceDetailTiming(), nil, func() {
			a.traceTimingRows(c, row, true)
		})
	case traceTool, traceSubTool:
		a.traceOverviewSection(c, t, locales.WbTraceDetailArguments(), nil, func() {
			if strings.TrimSpace(row.args) == "" {
				traceNoPayload(c)
				return
			}
			traceMonoText(c, row.args)
		})
		a.traceOverviewSection(c, t, locales.WbTraceDetailResult(), nil, func() {
			if row.noOutput || strings.TrimSpace(row.result) == "" {
				traceNoPayload(c)
				return
			}
			pattern.MarkdownView(pattern.MarkdownProps{Source: row.result, Size: 13})
		})
		a.traceOverviewSection(c, t, locales.WbTraceDetailTiming(), nil, func() {
			a.traceTimingRows(c, row, false)
		})
	default:
		if text := traceDetailText(row); text != "" {
			a.traceOverviewSection(c, t, locales.WbTraceTabPreview(), func() {
				a.traceTab.Set(traceTabPreview)
			}, func() {
				pattern.MarkdownView(pattern.MarkdownProps{Source: text, Size: 13})
			})
		}
		if len(row.raw) > 0 {
			a.traceOverviewSection(c, t, locales.WbTraceTabRaw(), func() {
				a.traceTab.Set(traceTabRaw)
			}, func() {
				traceMonoText(c, tracePrettyJSON(row.raw))
			})
		}
	}
}

// traceSourceField is the 来源 row: 请求 #N with the harness's jump chevron,
// which opens the raw payload here because this app has no request records.
func (a *App) traceSourceField(c traceColors, request int) {
	a.traceField(c, locales.WbTraceDetailSource(), false, func() {
		btn := ui.ButtonBase().Style(
			s.Gap(1), s.Align(s.Center), s.TextColor(c.secondary),
			s.Hover(s.TextColor(c.primary)),
		).Label(locales.WbTraceRequestLabel(request))
		btn.OnClick(func() { a.traceTab.Set(traceTabRaw) })
		btn.Children(func() {
			traceText(locales.WbTraceRequestLabel(request), 13, s.Weight(400), 1.5, c.secondary, false, 1)
			ui.Icon(icon.SVG(icon.ChevronRight)).Style(s.Width(11), s.Height(11), s.TextColor(c.caption))
		})
	})
}

// traceField is one 22 DIP label/value row on the harness's 94 DIP column.
func (a *App) traceField(c traceColors, label string, indent bool, value func()) {
	row := ui.Row().Style(
		s.Width(s.Fill), s.MinHeight(traceDetailFieldHeight), s.Padding(0, 14), s.Align(s.Center),
	)
	row.Children(func() {
		text := traceText(label, 13, s.Weight(400), 1.5, c.tertiary, false, 1)
		style := []s.Attr{s.Width(traceDetailLabelWidth), s.NoShrink(true)}
		if indent {
			style = append(style, s.PaddingLeft(12))
		}
		text.Style(style...)
		value()
	})
}

// traceOverviewSection is a heading plus a preview body. A nil onOpen draws
// the heading without the jump chevron.
func (a *App) traceOverviewSection(c traceColors, t *token.Set, label string, onOpen func(), body func()) {
	section := ui.Column().Style(s.Width(s.Fill))
	section.Children(func() {
		heading := ui.Row().Style(
			s.Width(s.Fill), s.Height(traceSectionHeight), s.Padding(0, 0, 3, 14), s.Align(s.End),
		)
		heading.Children(func() {
			if onOpen == nil {
				traceText(label, 13, s.Weight(600), 1.5, c.secondary, false, 1)
				return
			}
			btn := ui.ButtonBase().Style(
				s.Gap(3), s.Height(traceSectionHeight), s.Align(s.End), s.TextColor(c.secondary),
				s.Hover(s.TextColor(c.primary)),
			).Label(label)
			btn.OnClick(onOpen)
			btn.Children(func() {
				traceText(label, 13, s.Weight(600), 1.5, c.secondary, false, 1)
				ui.Icon(icon.SVG(icon.ChevronRight)).Style(s.Width(12), s.Height(12), s.TextColor(c.caption))
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.PaddingBottom(8)).Children(body)
	})
}

// traceMessagePreview renders an assistant message the way the inspector's
// preview does: the thinking quote, the answer's Markdown, then its calls.
func (a *App) traceMessagePreview(c traceColors, t *token.Set, led traceLedger, row traceRow) {
	detail := row.detail
	if detail == nil {
		return
	}
	if detail.thinking != "" {
		quote := ui.Column().Style(
			s.Width(s.Fill), s.Margin(6, 14, 0, 12), s.PaddingLeft(6),
			s.BorderWidth(0, 0, 0, 2), s.BorderColor(c.tertiary),
		)
		quote.Children(func() {
			a.traceThinkingToggle(c, detail.thinking)
		})
	}
	if detail.output != "" {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 14, 0, 14)).Children(func() {
			pattern.MarkdownView(pattern.MarkdownProps{Source: detail.output, Size: 13})
		})
	}
	for _, idx := range detail.callRows {
		if idx < 0 || idx >= len(led.rows) {
			continue
		}
		call := led.rows[idx]
		callBtn := ui.ButtonBase().Style(
			s.Width(s.Fill), s.Padding(4, 14, 4, 12), s.Gap(6), s.Align(s.Center), s.Overflow(s.Clip),
			s.Hover(s.Background(t.Color.State.Hover)),
		).Label(call.name)
		callBtn.OnClick(func() {
			a.traceSel.Set(idx)
			a.traceTab.Set(traceTabOverview)
		})
		callBtn.Children(func() {
			ui.Icon(icon.SVG(icon.Wrench)).Style(s.Width(12), s.Height(12), s.TextColor(c.caption))
			traceText(call.name, 12, s.Weight(400), 1.5, c.primary, true, 1)
			if call.args != "" {
				traceText(call.args, 12, s.Weight(400), 1.5, c.secondary, true, 1).
					Style(s.Grow(1), s.Overflow(s.Clip))
			}
		})
	}
}

// traceThinkingToggle is the 思考 disclosure. It starts open, as the harness
// opens the thought preview by default.
func (a *App) traceThinkingToggle(c traceColors, source string) {
	ui.Dynamic(func() {
		expanded := a.traceThink.Get()
		toggle := ui.ButtonBase().Style(
			s.Height(18), s.Gap(2), s.Align(s.Center), s.Justify(s.Start), s.AlignSelf(s.Start),
			s.TextColor(c.tertiary),
			s.Hover(s.TextColor(c.secondary)),
		).Label(locales.WbTraceDetailThinking())
		toggle.OnClick(func() { a.traceThink.Set(!a.traceThink.Peek()) })
		toggle.Children(func() {
			traceText(locales.WbTraceDetailThinking(), 12, s.Weight(600), 1.5, c.tertiary, false, 1)
			ui.Icon(ui.MustParseSVG([]byte(traceChevronSVG(expanded, c.caption)))).
				Style(s.Width(12), s.Height(12))
		})
		if expanded {
			ui.Column().Style(s.Width(s.Fill), s.PaddingBottom(8)).Children(func() {
				pattern.MarkdownView(pattern.MarkdownProps{Source: source, Size: 13, Quiet: true})
			})
		}
	})
}

// traceTimingRows is the 请求计时 block. A message keeps the full request
// timing; a tool keeps the start and its run duration.
func (a *App) traceTimingRows(c traceColors, row traceRow, request bool) {
	detail := row.detail
	start, first, end := time.Time{}, time.Time{}, time.Time{}
	if detail != nil {
		start, first, end = detail.startedAt, detail.firstTokenAt, detail.completedAt
	}
	if start.IsZero() {
		start = row.start
	}
	if end.IsZero() {
		end = row.end
	}
	fields := ui.Column().Style(s.Width(s.Fill))
	fields.Children(func() {
		a.traceField(c, locales.WbTraceTimingStarted(), false, func() {
			traceText(traceTimeText(start), 13, s.Weight(400), 1.5, c.primary, false, 1).
				Style(s.Grow(1))
		})
		if !request {
			a.traceField(c, locales.WbTraceDuration(), false, func() {
				traceText(traceDurationText(end.Sub(start)), 13, s.Weight(400), 1.5, c.primary, false, 1).
					Style(s.Grow(1))
			})
			return
		}
		a.traceField(c, locales.WbTraceTimingTotal(), false, func() {
			traceText(traceSpanDuration(start, end), 13, s.Weight(400), 1.5, c.primary, false, 1).
				Style(s.Grow(1))
		})
		a.traceField(c, locales.WbTraceTimingTTFT(), false, func() {
			traceText(traceSpanDuration(start, first), 13, s.Weight(400), 1.5, c.primary, false, 1).
				Style(s.Grow(1))
		})
		a.traceField(c, locales.WbTraceTimingGeneration(), false, func() {
			traceText(traceSpanDuration(first, end), 13, s.Weight(400), 1.5, c.primary, false, 1).
				Style(s.Grow(1))
		})
		a.traceField(c, locales.WbTraceTimingThroughput(), false, func() {
			traceText(traceThroughput(detail), 13, s.Weight(400), 1.5, c.primary, false, 1).
				Style(s.Grow(1))
		})
	})
}

// traceDetailPreview is the 预览 tab: the unclamped message preview.
func (a *App) traceDetailPreview(c traceColors, t *token.Set, led traceLedger, row traceRow) {
	if row.kind == traceMessage {
		a.traceMessagePreview(c, t, led, row)
		return
	}
	if text := traceDetailText(row); text != "" {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 14, 8, 14)).Children(func() {
			pattern.MarkdownView(pattern.MarkdownProps{Source: text, Size: 13})
		})
		return
	}
	traceNoPayload(c)
}

// traceDetailRaw is the 原始内容 tab: the event payload, pretty-printed and
// selectable.
func (a *App) traceDetailRaw(c traceColors, t *token.Set, row traceRow) {
	if len(row.raw) == 0 {
		traceNoPayload(c)
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(8, 14)).Children(func() {
		e := ui.Text(tracePrettyJSON(row.raw)).Style(
			s.Width(s.Fill), s.Font(theme.T().Fonts.Code), s.FontSize(12), s.LineHeight(1.5),
			s.TextColor(c.primary),
		)
		e.Selectable()
	})
}

// traceMonoText is a payload block in the code face.
func traceMonoText(c traceColors, text string) {
	e := ui.Text(text).Style(
		s.Width(s.Fill), s.Font(theme.T().Fonts.Code), s.FontSize(12), s.LineHeight(1.5),
		s.TextColor(c.primary), s.Padding(2, 14, 8, 14),
	)
	e.Selectable()
}

func traceNoPayload(c traceColors) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(2, 14, 8)).Children(func() {
		traceText(locales.WbTraceNoOutput(), 12, s.Weight(400), 1.5, c.caption, false, 1)
	})
}

// traceDetailText is the plain source a non-assistant record previews.
func traceDetailText(row traceRow) string {
	if row.detail != nil && row.detail.output != "" {
		return row.detail.output
	}
	if row.text != "" {
		return row.text
	}
	return row.result
}

// traceLocation is the header's position label: 第 N 轮 · 第 M 步, or the
// event type for records before the first turn.
func traceLocation(row traceRow) string {
	if row.turn <= 0 {
		if row.eventType != "" {
			return string(row.eventType)
		}
		return "—"
	}
	if row.step <= 0 {
		return locales.WbTraceTurnLabel(row.turn)
	}
	return locales.WbTraceDetailLocation(row.turn, row.step)
}

func traceStatusText(status string) string {
	switch status {
	case "running":
		return locales.WbTraceStatusRunning()
	case "failed":
		return locales.WbTraceStatusFailed()
	}
	return locales.WbTraceStatusCompleted()
}

// traceSpanDuration formats a duration between two stamps, or 未记录 when one
// stamp is missing.
func traceSpanDuration(from, to time.Time) string {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return locales.WbTraceNotRecorded()
	}
	return traceDurationText(to.Sub(from))
}

func traceDurationText(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Second {
		return locales.WbTraceUnitMilliseconds(fmt.Sprint(d.Milliseconds()))
	}
	return locales.WbTraceUnitSeconds(fmt.Sprintf("%.2f", d.Seconds()))
}

func traceTimeText(at time.Time) string {
	if at.IsZero() {
		return "—"
	}
	return at.Local().Format("2006-01-02 15:04:05.000")
}

func traceThroughput(detail *traceDetail) string {
	if detail == nil || !detail.usageReported || detail.usage.OutputTokens <= 0 {
		return locales.WbTraceNotRecorded()
	}
	if detail.firstTokenAt.IsZero() || detail.completedAt.IsZero() {
		return locales.WbTraceNotRecorded()
	}
	seconds := detail.completedAt.Sub(detail.firstTokenAt).Seconds()
	if seconds <= 0 {
		return locales.WbTraceNotRecorded()
	}
	return locales.WbTraceUnitTokensPerSecond(fmt.Sprintf("%.1f", float64(detail.usage.OutputTokens)/seconds))
}

func tracePrettyJSON(raw json.RawMessage) string {
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return string(raw)
	}
	return out.String()
}

// traceChevronSVG is the thinking disclosure's 12 DIP chevron: right while
// closed, down while open.
func traceChevronSVG(expanded bool, color s.Color) string {
	path := `M4.5 6.25 8 9.75l3.5-3.5`
	if expanded {
		path = `M4.5 9.75 8 6.25l3.5 3.5`
	}
	return `<svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="` +
		traceHex(color) + `" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">` +
		`<path d="` + path + `"/></svg>`
}
