package app

// The trajectory panel ("会话事件") ports deepseek-harness's 轨迹 view:
// ui-trajectory's 32 DIP toolbar, 50 DIP three-lane timeline and 30 DIP
// ledger. Geometry, typography and the kind hues follow that view
// (ui-theme/src/styles/design-platform.css); the panel itself stays on
// Veylo's own background, because the dock card keeps its surface.

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/locales"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

// Trajectory geometry, in DIPs, from ui-trajectory's CSS.
const (
	traceToolbarHeight = 32
	tracePlotHeight    = 50
	traceLabelWidth    = 44
	traceRowHeight     = 30
	traceEventWidth    = 84
	traceTagHeight     = 19
	traceSummaryHeight = 20
	traceLaneHeight    = 14
	traceBarHeight     = 8
	traceBarTop        = 7
	traceSpanDim       = 0.78
	traceSearchDim     = 0.14
)

// The harness's toolbar clock: 12 DIP, 1.25 stroke, from a 16 square.
const traceClockSVG = `<svg width="12" height="12" viewBox="0 0 16 16" fill="none" ` +
	`stroke="currentColor" stroke-width="1.25" stroke-linecap="round" stroke-linejoin="round">` +
	`<circle cx="8" cy="8" r="5.25"/><path d="M8 4.75V8l2.25 1.5"/></svg>`

// traceColors is the harness's ink, border and kind hues, plus the surface
// it mixes the two kind fills over, resolved once per mount. Backgrounds and
// controls take Veylo's tokens at the call site.
type traceColors struct {
	line1, line2              s.Color
	primary, secondary        s.Color
	tertiary, caption         s.Color
	business, success, warn   s.Color
	brand, error, errorSecond s.Color
	warnTertiary              s.Color
	successTertiary           s.Color
	modulePlatform            s.Color
	userFg, userBg            s.Color
	contextFg, contextBg      s.Color
	messageFg, messageBg      s.Color
	toolFg, toolBg            s.Color
	subFg, subBg              s.Color
	systemFg, systemBg        s.Color
}

func traceColorsFor(app token.Appearance) traceColors {
	var c traceColors
	surface := s.RGB(255, 255, 255)
	if app == token.Dark {
		surface = s.RGB(35, 35, 36)
		c.line1 = s.RGBA(255, 255, 255, 0.06)
		c.line2 = s.RGBA(255, 255, 255, 0.12)
		c.primary = s.RGB(249, 250, 251)
		c.secondary = s.RGB(207, 211, 214)
		c.tertiary = s.RGB(173, 178, 184)
		c.caption = s.RGB(129, 133, 140)
		c.business = s.RGB(122, 170, 255)
		c.success = s.RGB(34, 197, 94)
		c.warn = s.RGB(221, 134, 41)
		c.brand = s.RGB(86, 134, 254)
		c.error = s.RGB(242, 90, 90)
		c.errorSecond = s.RGB(242, 90, 90)
		c.warnTertiary = s.RGB(39, 36, 31)
		c.successTertiary = s.RGB(35, 60, 44)
		c.modulePlatform = s.RGB(53, 54, 56)
	} else {
		c.line1 = s.RGBA(0, 0, 0, 0.04)
		c.line2 = s.RGBA(0, 0, 0, 0.10)
		c.primary = s.RGB(15, 17, 21)
		c.secondary = s.RGB(97, 102, 107)
		c.tertiary = s.RGB(129, 133, 140)
		c.caption = s.RGB(173, 178, 184)
		c.business = s.RGB(65, 118, 230)
		c.success = s.RGB(34, 197, 94)
		c.warn = s.RGB(221, 134, 41)
		c.brand = s.RGB(65, 118, 230)
		c.error = s.RGB(236, 19, 19)
		c.errorSecond = s.RGB(242, 90, 90)
		c.warnTertiary = s.RGB(254, 245, 231)
		c.successTertiary = s.RGB(230, 250, 237)
		c.modulePlatform = s.RGB(249, 250, 251)
	}
	c.userFg, c.userBg = c.success, c.successTertiary
	c.contextFg = c.success.Mix(c.secondary, 0.32)
	c.contextBg = c.successTertiary
	c.messageFg = c.brand.Mix(c.errorSecond, 0.40)
	c.messageBg = c.brand.Mix(c.errorSecond, 0.45).Mix(surface, 0.85)
	c.toolFg, c.toolBg = c.warn, c.warnTertiary
	c.subFg = c.warn.Mix(c.tertiary, 0.38)
	c.subBg = c.warnTertiary.Mix(surface, 0.42)
	c.systemFg, c.systemBg = c.secondary, c.modulePlatform
	return c
}

// spanPaint is the timeline bar color before its opacity, and whether the
// span keeps full opacity.
func (c traceColors) spanPaint(kind traceKind, isError bool) s.Color {
	if isError {
		return c.error
	}
	switch kind {
	case traceMessage:
		return c.messageFg
	case traceTool, traceSubTool:
		return c.warn
	case traceUser:
		return c.business
	case traceContext:
		return c.contextFg
	}
	return c.secondary
}

func (c traceColors) spanFull(kind traceKind) bool {
	return kind == traceMessage || kind == traceTool || kind == traceSubTool
}

func (c traceColors) tag(kind traceKind) (fg, bg s.Color, label string) {
	switch kind {
	case traceUser:
		return c.userFg, c.userBg, locales.WbTraceKindUser()
	case traceContext:
		return c.contextFg, c.contextBg, locales.WbTraceKindContext()
	case traceMessage:
		return c.messageFg, c.messageBg, locales.WbTraceKindAssistant()
	case traceTool:
		return c.toolFg, c.toolBg, locales.WbTraceKindTool()
	case traceSubTool:
		return c.subFg, c.subBg, locales.WbTraceKindSubTool()
	}
	return c.systemFg, c.systemBg, locales.WbTraceKindSystem()
}

// traceKind is one ledger record, matching the harness's cell kinds.
type traceKind uint8

const (
	traceSystem traceKind = iota
	traceUser
	traceContext
	traceMessage
	traceTool
	traceSubTool
)

func traceLane(kind traceKind) int {
	switch kind {
	case traceTool, traceSubTool:
		return 2
	case traceMessage:
		return 1
	}
	return 0
}

// traceRow is one ledger record. Text is what the row shows; a tool row also
// keeps its name, arguments and result apart so the row can lay them out as
// the harness does: name, arguments, then an arrow and the result. The detail
// fields feed the inspector beside the ledger.
type traceRow struct {
	kind      traceKind
	text      string
	name      string
	args      string
	result    string
	hasResult bool
	noOutput  bool
	isError   bool
	start     time.Time
	end       time.Time
	turn      int
	group     int
	step      int
	requestNo int
	request   bool
	call      core.CallID
	child     core.SessionID
	source    int
	// raw is the payload the row was built from, shown by 原始内容.
	raw       json.RawMessage
	eventType core.SessionEventType
	detail    *traceDetail
}

// traceDetail is what the inspector shows for one row: the request's usage
// and timing, the message parts, and the calls that belong to it.
type traceDetail struct {
	status        string
	usage         core.TokenUsage
	usageReported bool
	startedAt     time.Time
	firstTokenAt  time.Time
	completedAt   time.Time
	thinking      string
	output        string
	model         string
	callRows      []int
}

// traceSpan is one record in the three-lane timeline.
type traceSpan struct {
	kind    traceKind
	isError bool
	lane    int
	start   time.Time
	end     time.Time
	source  int
}

type traceLedger struct {
	rows  []traceRow
	spans []traceSpan
}

// traceEntry is one drawn row: a record, or a collapsed group's summary.
type traceEntry struct {
	row     traceRow
	index   int
	summary string
}

// buildTrace projects the session log into trajectory rows. Tool rows come
// from the assistant message's calls, then take their result and timing from
// tool.started and tool.finished, so the ledger keeps the model's order even
// though the log records the execution later. Each assistant message is one
// request: its trace metadata feeds the inspector's token and timing rows.
func buildTrace(events []core.SessionEvent) traceLedger {
	var led traceLedger
	turn := 0
	group := 0
	requestNo := 0
	lastStep := 0
	prev := time.Time{}
	byCall := map[core.CallID]int{}
	byChild := map[core.SessionID]int{}
	groupTools := map[[2]int][]int{}

	appendRow := func(row traceRow) int {
		row.source = len(led.rows)
		led.rows = append(led.rows, row)
		return len(led.rows) - 1
	}
	startAt := func(at time.Time) time.Time {
		if !prev.IsZero() {
			return prev
		}
		return at
	}
	systemRow := func(e core.SessionEvent, text string) {
		appendRow(traceRow{
			kind: traceSystem, text: text, start: e.At, end: e.At, turn: turn,
			step: lastStep, raw: e.Payload, eventType: e.Type,
			detail: &traceDetail{status: "completed", startedAt: e.At, completedAt: e.At},
		})
	}

	for _, e := range events {
		switch e.Type {
		case core.TypeSessionCreated:
			d, _ := core.DecodeEventPayload[core.SessionCreatedData](e)
			systemRow(e, traceFields(
				"thread="+d.Thread, "workspace="+d.Workspace, "origin="+d.Origin,
			))
		case core.TypeSessionForked:
			d, _ := core.DecodeEventPayload[core.SessionForkedData](e)
			systemRow(e, "session.forked · from "+string(d.From)+" @"+strconv.FormatUint(d.AtSeq, 10))
		case core.TypeSessionModel:
			d, _ := core.DecodeEventPayload[core.ModelSetData](e)
			systemRow(e, traceFields("model="+d.Model, "profile="+d.Profile))
		case core.TypeSessionMode:
			d, _ := core.DecodeEventPayload[core.ModeSetData](e)
			systemRow(e, "mode="+d.Mode)
		case core.TypeTurnStarted:
			turn++
			lastStep = 0
		case core.TypeMessageUser:
			d, err := core.DecodeEventPayload[core.MessageData](e)
			if err != nil {
				continue
			}
			if text := traceMessageText(d.Message.Parts); text != "" {
				start := startAt(e.At)
				appendRow(traceRow{
					kind: traceUser, text: text, start: start, end: e.At, turn: turn,
					step: e.Step + 1, raw: e.Payload, eventType: e.Type,
					detail: &traceDetail{
						status: "completed", output: text,
						startedAt: start, completedAt: e.At,
					},
				})
			}
		case core.TypeMessageReminder:
			d, err := core.DecodeEventPayload[core.MessageData](e)
			if err != nil {
				continue
			}
			if text := traceMessageText(d.Message.Parts); text != "" {
				start := startAt(e.At)
				appendRow(traceRow{
					kind: traceContext, text: text, start: start, end: e.At, turn: turn,
					step: e.Step + 1, raw: e.Payload, eventType: e.Type,
					detail: &traceDetail{
						status: "completed", output: text,
						startedAt: start, completedAt: e.At,
					},
				})
			}
		case core.TypeMessageAssistant:
			d, err := core.DecodeEventPayload[core.MessageData](e)
			if err != nil {
				continue
			}
			group++
			requestNo++
			lastStep = e.Step + 1
			start := startAt(e.At)
			finish := e.At
			step := e.Step + 1
			detail := &traceDetail{
				status: "completed", model: d.Message.Model,
				startedAt: start, completedAt: finish,
			}
			if d.Trace != nil {
				detail.usage = d.Trace.Usage
				detail.usageReported = d.Trace.UsageReported
				if !d.Trace.StartedAt.IsZero() {
					detail.startedAt = d.Trace.StartedAt
					start = d.Trace.StartedAt
				}
				detail.firstTokenAt = d.Trace.FirstTokenAt
				if !d.Trace.CompletedAt.IsZero() {
					detail.completedAt = d.Trace.CompletedAt
					finish = d.Trace.CompletedAt
				}
			}
			thinking, text := traceMessageParts(d.Message.Parts)
			detail.thinking = thinking
			detail.output = text
			request := true
			toolKey := [2]int{turn, group}
			if text != "" {
				appendRow(traceRow{
					kind: traceMessage, text: text, start: start, end: finish,
					turn: turn, group: group, step: step, requestNo: requestNo,
					request: request, raw: e.Payload, eventType: e.Type,
					detail: detail,
				})
				request = false
			}
			for _, p := range d.Message.Parts {
				if p.Kind != core.PartToolCall || p.Call == nil {
					continue
				}
				toolDetail := &traceDetail{
					status: "running", model: d.Message.Model,
					startedAt: start,
				}
				idx := appendRow(traceRow{
					kind: traceTool, name: p.Call.Name, args: traceCompactJSON(p.Call.Args),
					start: start, end: start, turn: turn, group: group, step: step,
					requestNo: requestNo, request: request, call: p.Call.ID,
					raw: e.Payload, eventType: e.Type, detail: toolDetail,
				})
				request = false
				byCall[p.Call.ID] = idx
				groupTools[toolKey] = append(groupTools[toolKey], idx)
			}
		case core.TypeToolStarted:
			d, err := core.DecodeEventPayload[core.ToolStartedData](e)
			if err != nil {
				continue
			}
			if idx, ok := byCall[d.Call]; ok {
				led.rows[idx].start = e.At
				if led.rows[idx].detail != nil {
					led.rows[idx].detail.startedAt = e.At
				}
				continue
			}
			idx := appendRow(traceRow{
				kind: traceTool, name: d.Name, start: e.At, end: e.At, turn: turn,
				step: lastStep, raw: e.Payload, eventType: e.Type,
				detail: &traceDetail{status: "running", startedAt: e.At},
			})
			byCall[d.Call] = idx
		case core.TypeToolFinished:
			d, err := core.DecodeEventPayload[core.ToolFinishedData](e)
			if err != nil {
				continue
			}
			idx, ok := byCall[d.Call]
			if !ok {
				idx = appendRow(traceRow{
					kind: traceTool, name: d.Name, start: e.At, end: e.At, turn: turn,
					step: lastStep, raw: e.Payload, eventType: e.Type,
					detail: &traceDetail{status: "running", startedAt: e.At},
				})
				byCall[d.Call] = idx
			}
			row := &led.rows[idx]
			row.end = e.At
			row.isError = d.Status != "" && d.Status != "ok"
			row.hasResult = true
			row.result = traceResultText(d.Result)
			row.noOutput = row.result == ""
			row.raw = e.Payload
			row.eventType = e.Type
			if row.detail != nil {
				row.detail.status = traceToolStatus(d.Status)
				row.detail.completedAt = e.At
			}
		case core.TypeInteractionRequested:
			d, err := core.DecodeEventPayload[core.InteractionRequestedData](e)
			if err != nil {
				continue
			}
			systemRow(e, traceInteraction(d.Interaction))
		case core.TypeInteractionResolved:
			d, err := core.DecodeEventPayload[core.InteractionResolvedData](e)
			if err != nil {
				continue
			}
			systemRow(e, traceFields("interaction resolved", "by="+d.By))
		case core.TypeCompactBoundary:
			d, _ := core.DecodeEventPayload[core.CompactBoundaryData](e)
			systemRow(e, "compact boundary · upto seq "+strconv.FormatUint(d.UptoSeq, 10))
		case core.TypeCompactMicro:
			d, _ := core.DecodeEventPayload[core.CompactMicroData](e)
			systemRow(e, "micro compact · "+strconv.Itoa(d.Calls)+" calls")
		case core.TypeChangeRecorded:
			d, _ := core.DecodeEventPayload[core.ChangeRecordedData](e)
			systemRow(e, traceFields("change.recorded", "turn="+string(d.Turn), "level="+strconv.Itoa(d.Level)))
		case core.TypeChangeRestored:
			d, _ := core.DecodeEventPayload[core.ChangeRestoredData](e)
			systemRow(e, "change.restored · turn="+string(d.Turn))
		case core.TypeSubagentSpawned:
			d, _ := core.DecodeEventPayload[core.SubagentSpawnedData](e)
			name := d.Agent
			if name == "" {
				name = "subagent"
			}
			idx := appendRow(traceRow{
				kind: traceSubTool, name: name, text: traceFields("child="+string(d.Child), d.Workspace),
				start: e.At, end: e.At, turn: turn, step: lastStep, call: d.Call,
				raw: e.Payload, eventType: e.Type,
				detail: &traceDetail{status: "running", startedAt: e.At},
			})
			byChild[d.Child] = idx
		case core.TypeSubagentFinished:
			d, _ := core.DecodeEventPayload[core.SubagentFinishedData](e)
			idx, ok := byChild[d.Child]
			if !ok {
				idx = appendRow(traceRow{
					kind: traceSubTool, name: "subagent", text: "child=" + string(d.Child),
					start: e.At, end: e.At, turn: turn, step: lastStep,
					raw: e.Payload, eventType: e.Type,
					detail: &traceDetail{status: "running", startedAt: e.At},
				})
				byChild[d.Child] = idx
			}
			row := &led.rows[idx]
			row.end = e.At
			row.hasResult = true
			row.result = d.Status
			row.isError = d.Status != "" && d.Status != "ok"
			row.raw = e.Payload
			row.eventType = e.Type
			if row.detail != nil {
				row.detail.status = traceToolStatus(d.Status)
				row.detail.completedAt = e.At
			}
		case core.TypeRecoveryApplied:
			d, _ := core.DecodeEventPayload[core.RecoveryAppliedData](e)
			systemRow(e, traceFields("recovery.applied", strings.Join(d.Repairs, ", ")))
		}
		prev = e.At
	}
	// A message's preview lists the calls of its own request. Linking after
	// the loop catches results that arrived after the message was recorded.
	for i := range led.rows {
		row := &led.rows[i]
		if row.kind != traceMessage || row.detail == nil || row.group == 0 {
			continue
		}
		row.detail.callRows = groupTools[[2]int{row.turn, row.group}]
	}

	for _, row := range led.rows {
		if row.end.Before(row.start) || row.end.IsZero() {
			row.end = row.start
		}
		led.spans = append(led.spans, traceSpan{
			kind: row.kind, isError: row.isError, lane: traceLane(row.kind),
			start: row.start, end: row.end, source: row.source,
		})
	}
	return led
}

// traceDisplay filters the ledger for the live search and folds the groups
// the toolbar collapsed: a turn becomes one summary line, an assistant's
// calls become one summary line after it, and collapsed subcalls drop out.
func traceDisplay(rows []traceRow, query string, collapseTurns, collapseCalls, collapseSubs bool) []traceEntry {
	kept := make([]traceRow, 0, len(rows))
	needle := strings.ToLower(strings.TrimSpace(query))
	for _, row := range rows {
		if needle != "" && !traceMatches(row, needle) {
			continue
		}
		if collapseSubs && row.kind == traceSubTool {
			continue
		}
		kept = append(kept, row)
	}

	if collapseTurns {
		counts := map[int]int{}
		for _, row := range kept {
			if row.turn > 0 {
				counts[row.turn]++
			}
		}
		seen := map[int]bool{}
		out := make([]traceEntry, 0, len(kept))
		for _, row := range kept {
			if row.turn <= 0 {
				out = append(out, traceEntry{row: row, index: row.source})
				continue
			}
			if !seen[row.turn] {
				seen[row.turn] = true
				out = append(out, traceEntry{summary: locales.WbTraceTurnSummary(row.turn, counts[row.turn])})
			}
		}
		return out
	}

	out := make([]traceEntry, 0, len(kept))
	for i := 0; i < len(kept); i++ {
		row := kept[i]
		out = append(out, traceEntry{row: row, index: row.source})
		if !collapseCalls || row.kind != traceMessage || row.group <= 0 {
			continue
		}
		names := make([]string, 0, 4)
		j := i + 1
		for j < len(kept) && kept[j].kind == traceTool && kept[j].group == row.group {
			names = append(names, kept[j].name)
			j++
		}
		if len(names) > 0 {
			out = append(out, traceEntry{
				summary: locales.WbTraceCallSummary(len(names)) + " · " + strings.Join(names, ", "),
			})
			i = j - 1
		}
	}
	return out
}

func traceMatches(row traceRow, needle string) bool {
	hay := row.text + " " + row.name + " " + row.args + " " + row.result
	return strings.Contains(strings.ToLower(hay), needle)
}

// traceBars places spans along the track. The sequence projection gives each
// record the same slot, with the harness's 8 percent / 1 DIP gap; the
// recorded projection scales each duration and closes the idle gaps between
// operations, as switching 时长 on does.
func traceBars(spans []traceSpan, trackW float32, actual bool) []traceBar {
	bars := make([]traceBar, len(spans))
	if trackW <= 0 || len(spans) == 0 {
		return bars
	}
	if !actual {
		slot := trackW / float32(len(spans))
		gap := slot * 0.08
		if gap > 1 {
			gap = 1
		}
		for i := range spans {
			bars[i] = traceBar{x: float32(i)*slot + gap, w: max(2, slot-2*gap)}
		}
		return bars
	}
	type timed struct {
		at         int
		start, end float64
	}
	order := make([]timed, len(spans))
	for i, span := range spans {
		start := float64(span.start.UnixNano()) / 1e6
		end := start
		if !span.end.IsZero() && span.end.After(span.start) {
			end = float64(span.end.UnixNano()) / 1e6
		}
		order[i] = timed{at: i, start: start, end: end}
	}
	sort.SliceStable(order, func(a, b int) bool {
		if order[a].start == order[b].start {
			return order[a].end < order[b].end
		}
		return order[a].start < order[b].start
	})
	eff := make([]traceBar, len(spans))
	origin := order[0].start
	removed := 0.0
	covered := origin
	total := 0.0
	for _, item := range order {
		if item.start > covered {
			removed += item.start - covered
		}
		x := item.start - origin - removed
		eff[item.at] = traceBar{x: float32(x), w: float32(item.end - item.start)}
		if item.end > covered {
			covered = item.end
		}
		total = max(total, x+(item.end-item.start))
	}
	if total <= 0 {
		total = 1
	}
	for i := range spans {
		bars[i] = traceBar{
			x: eff[i].x / float32(total) * trackW,
			w: max(2, eff[i].w/float32(total)*trackW),
		}
	}
	return bars
}

type traceBar struct{ x, w float32 }

// tracePanel is the conversation card's trajectory view: the toolbar, the
// timeline over all records, and the ledger the toolbar's folds and search act
// on. bottomPad keeps the last rows clear of the floating composer.
func (a *App) tracePanel(bottomPad float32) ui.Element {
	return a.traceSurface(buildTrace(a.recentEvents(0)), bottomPad)
}

// traceSurface draws a built ledger: the toolbar and timeline stay fixed and
// the ledger scrolls, as ui-trajectory's view does. A selected record opens the
// inspector on the right of the ledger.
func (a *App) traceSurface(led traceLedger, bottomPad float32) ui.Element {
	t := theme.T()
	c := traceColorsFor(t.Appearance)
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(t.Color.Bg.Canvas))
	root.Children(func() {
		a.traceToolbar(c, t)
		ui.Dynamic(func() {
			query := a.traceQuery.Get()
			actual := a.traceActual.Get()
			turns := a.traceTurns.Get()
			calls := a.traceCalls.Get()
			subs := a.traceSubs.Get()
			selected := a.traceSel.Get()
			a.traceTimeline(c, t, led, query, actual)
			entries := traceDisplay(led.rows, query, turns, calls, subs)
			body := ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip))
			body.Children(func() {
				scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(s.Fill))
				if a.traceScroll != nil {
					scroll = scroll.TrackScroll(a.traceScroll)
				}
				scroll.Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.PaddingBottom(bottomPad)).Children(func() {
						if len(entries) == 0 {
							ui.Row().Style(
								s.Width(s.Fill), s.Height(72), s.Justify(s.Center), s.Align(s.Center),
							).Children(func() {
								traceText(locales.WbTraceEmpty(), 12, s.Weight(400), 1.5, c.caption, false, 1)
							})
							return
						}
						for _, entry := range entries {
							a.traceRow(c, t, entry, selected)
						}
					})
				})
				if selected >= 0 && selected < len(led.rows) {
					a.traceDetails(c, t, led, selected, bottomPad)
				}
			})
		})
	})
	return root
}

// traceEventColumnWidth is the harness's first column: 84 DIP for Chinese
// labels, 122 for the longer English kind names.
func traceEventColumnWidth() float32 {
	if strings.HasPrefix(i18n.Locale(), "zh") {
		return 84
	}
	return 122
}

func (a *App) traceToolbar(c traceColors, t *token.Set) ui.Element {
	bar := ui.Row().Style(
		s.Width(s.Fill), s.Height(traceToolbarHeight), s.Padding(4, 6, 4, 6),
		s.Gap(8), s.Align(s.Center), s.Background(t.Color.Bg.Canvas),
		s.BorderWidth(0, 0, 0.5, 0), s.BorderColor(c.line2),
	)
	bar.Children(func() {
		ui.Dynamic(func() {
			actual := a.traceActual.Get()
			turns := a.traceTurns.Get()
			calls := a.traceCalls.Get()
			subs := a.traceSubs.Get()
			actions := ui.Row().Style(s.Gap(2), s.Align(s.Center))
			actions.Children(func() {
				a.traceDurationToggle(c, t, actual)
				a.traceFoldAction(c, t, locales.WbTraceTurns(), turns, func() {
					a.traceTurns.Set(!a.traceTurns.Peek())
				})
				a.traceFoldAction(c, t, locales.WbTraceCalls(), calls, func() {
					a.traceCalls.Set(!a.traceCalls.Peek())
				})
				a.traceFoldAction(c, t, locales.WbTraceSubCalls(), subs, func() {
					a.traceSubs.Set(!a.traceSubs.Peek())
				})
			})
		})
		ui.Row().Style(s.Grow(1))
		search := ui.Row().Style(
			s.Width(164), s.MinWidth(84), s.Height(22), s.Padding(0, 6),
			s.Gap(4), s.Align(s.Center), s.BorderWidth(0.5), s.BorderColor(t.Color.Border.Default),
			s.Radius(8), s.Background(t.Color.Bg.Input),
			s.Hover(s.BorderColor(c.caption)),
		)
		search.Children(func() {
			ui.Icon(ui.MustParseSVG([]byte(iconSearch(c.caption))))
			ui.TextInputBase(a.traceQuery).
				Placeholder(locales.WbTraceSearch()).
				Style(
					s.Grow(1), s.Height(18), s.MinWidth(0),
					s.FontSize(12), s.LineHeight(1.5),
					s.TextColor(c.primary), s.PlaceholderColor(c.caption),
					s.Background(s.Transparent), s.BorderWidth(0),
				).
				Label(locales.WbTraceSearch())
		})
	})
	return bar
}

func (a *App) traceDurationToggle(c traceColors, t *token.Set, on bool) {
	color := c.tertiary
	if on {
		color = c.primary
	}
	btn := ui.ButtonBase().Style(
		s.Height(20), s.Padding(0, 7), s.Gap(4), s.Radius(8), s.Align(s.Center),
		s.TextColor(color),
		s.Hover(s.Background(t.Color.State.Hover), s.TextColor(c.primary)),
		s.When(on, s.Background(t.Color.State.Hover)),
	).Label(locales.WbTraceDuration())
	btn.OnClick(func() {
		a.traceActual.Set(!a.traceActual.Peek())
	})
	btn.Children(func() {
		ui.Icon(ui.MustParseSVG([]byte(traceClockSVG))).
			Style(s.Width(12), s.Height(12), s.TextColor(color))
		traceText(locales.WbTraceDuration(), 12, s.Weight(400), 1.5, color, false, 1)
	})
}

func (a *App) traceFoldAction(c traceColors, t *token.Set, label string, folded bool, toggle func()) {
	glyph := "⊟"
	if folded {
		glyph = "⊞"
	}
	btn := ui.ButtonBase().Style(
		s.Height(20), s.Padding(0, 5), s.Gap(4), s.Radius(8), s.Align(s.Center),
		s.TextColor(c.tertiary),
		s.Hover(s.Background(t.Color.State.Hover), s.TextColor(c.primary)),
	)
	btn.Label(label)
	btn.OnClick(toggle)
	btn.Children(func() {
		traceText(glyph, 14, s.Weight(400), 1, c.tertiary, true, 1)
		traceText(label, 12, s.Weight(400), 1.5, c.tertiary, false, 1)
	})
}

func (a *App) traceTimeline(c traceColors, t *token.Set, led traceLedger, query string, actual bool) {
	match := make([]bool, len(led.rows))
	needle := strings.ToLower(strings.TrimSpace(query))
	for i, row := range led.rows {
		match[i] = needle == "" || traceMatches(row, needle)
	}

	plot := ui.Box().Style(
		s.Width(s.Fill), s.Height(tracePlotHeight), s.Background(t.Color.Bg.Canvas),
		s.Overflow(s.Clip), s.BorderWidth(0, 0, 0.5, 0), s.BorderColor(c.line2),
	)
	plot.Children(func() {
		labels := []string{locales.WbTraceLaneInput(), locales.WbTraceLaneModel(), locales.WbTraceLaneTools()}
		for i, label := range labels {
			ui.Row().Style(
				s.Position(s.Absolute), s.Left(0), s.Top(traceBarTop+traceLaneHeight*float32(i)),
				s.Width(traceLabelWidth-3), s.Height(traceBarHeight), s.Align(s.Center),
				s.Justify(s.End),
			).Children(func() {
				traceText(label, 10, s.Weight(400), 1, c.caption, false, 1)
			})
		}
		if len(led.spans) == 0 {
			ui.Row().Style(
				s.Position(s.Absolute), s.Left(traceLabelWidth), s.Right(0), s.Top(0),
				s.Height(tracePlotHeight), s.Justify(s.Center), s.Align(s.Center),
			).Children(func() {
				traceText(locales.WbTraceNoTiming(), 12, s.Weight(400), 1.5, c.caption, false, 1)
			})
		}
	})
	plot.Draw(func(p *ui.Painter, r ui.Rect) {
		// The label column's divider, then the bars on their three lanes.
		p.Fill(ui.Rect{X: r.X + traceLabelWidth, Y: r.Y, W: 0.5, H: r.H}, c.line1, 0)
		bars := traceBars(led.spans, r.W-traceLabelWidth, actual)
		for i, bar := range bars {
			span := led.spans[i]
			color := c.spanPaint(span.kind, span.isError)
			if !match[span.source] {
				color = color.Alpha(traceSearchDim)
			} else if !c.spanFull(span.kind) {
				color = color.Alpha(traceSpanDim)
			}
			y := r.Y + traceBarTop + float32(span.lane)*traceLaneHeight
			p.Fill(ui.Rect{
				X: r.X + traceLabelWidth + bar.x, Y: y, W: bar.w, H: traceBarHeight,
			}, color, 1)
		}
	})
}

func (a *App) traceRow(c traceColors, t *token.Set, entry traceEntry, selected int) {
	if entry.summary != "" {
		row := ui.Row().Style(
			s.Width(s.Fill), s.Height(traceSummaryHeight), s.Background(t.Color.Bg.Canvas),
			s.BorderWidth(0, 0, 0.5, 0), s.BorderColor(c.line1),
			s.Hover(s.Background(t.Color.State.Hover)),
		)
		row.Children(func() {
			ui.Row().Style(s.Width(traceEventColumnWidth()))
			content := ui.Row().Style(
				s.Grow(1), s.Padding(0, 8, 0, 4), s.Align(s.Center), s.Overflow(s.Clip),
			)
			content.Children(func() {
				traceText("…", 12, s.Weight(600), 16.0/12.0, c.tertiary, false, 1).Style(s.MarginRight(6))
				traceText(entry.summary, 12, s.Weight(400), 16.0/12.0, c.secondary, false, 1).
					Style(s.Grow(1), s.NoShrink(true))
			})
		})
		return
	}

	row := entry.row
	isSelected := selected == row.source
	elem := ui.ButtonBase().Style(
		s.Width(s.Fill), s.Height(traceRowHeight), s.Background(t.Color.Bg.Canvas),
		s.BorderWidth(0, 0, 0.5, 0), s.BorderColor(c.line1),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.When(isSelected, s.Background(t.Color.State.SelectedInactive)),
	).Label(traceRowLabel(row))
	elem.OnClick(func() {
		a.traceSel.Set(row.source)
		a.traceTab.Set(traceTabOverview)
	})
	elem.Children(func() {
		if isSelected {
			rail := c.business
			if row.isError {
				rail = c.error
			}
			ui.Box().Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0),
				s.Width(3), s.Background(rail),
			)
		}
		event := ui.Row().Style(
			s.Width(traceEventColumnWidth()), s.Height(s.Fill), s.Padding(0, 4, 0, 36),
			s.Align(s.Center), s.Justify(s.End),
		)
		event.Children(func() {
			fg, bg, label := c.tag(row.kind)
			tag := ui.Row().Style(
				s.Height(traceTagHeight), s.Padding(0, 5), s.Radius(4),
				s.Background(bg), s.Align(s.Center),
			)
			tag.Children(func() {
				traceText(label, 10, s.Weight(650), 1.6, fg, false, 1).Style(s.LetterSpacing(0.35))
			})
		})
		content := ui.Row().Style(
			s.Grow(1), s.Height(s.Fill), s.Padding(0, 8, 0, 4),
			s.Align(s.Center), s.Overflow(s.Clip), s.Gap(8),
		)
		content.Children(func() {
			switch {
			case row.kind == traceTool && row.hasResult:
				a.traceToolContent(c, row)
			case row.kind == traceTool || row.kind == traceSubTool:
				request := ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(7))
				request.Children(func() {
					traceText(row.name, 12, s.Weight(400), 1.5, c.primary, true, 1)
					if row.args != "" {
						traceText(row.args, 12, s.Weight(400), 1.5, c.secondary, true, 1).Style(s.Grow(1))
					}
				})
			case row.isError:
				traceText(row.text, 12, s.Weight(400), 1.5, c.error, false, 1).Style(s.Grow(1))
			default:
				traceText(row.text, 12, s.Weight(400), 1.5, c.primary, false, 1).Style(s.Grow(1))
			}
		})
		if row.request {
			dot := ui.Box().Style(
				s.Position(s.Absolute), s.Left(15.5), s.Top(-4.5),
				s.Width(9), s.Height(9), s.Radius(4.5), s.Background(t.Color.Bg.Canvas),
			)
			dot.Children(func() {
				ui.Box().Style(
					s.Position(s.Absolute), s.Left(2), s.Top(2),
					s.Width(5), s.Height(5), s.Radius(2.5), s.Background(c.caption),
				)
			})
		}
	})
}

// traceRowLabel names a row for assistive technology.
func traceRowLabel(row traceRow) string {
	_, _, kind := traceColors{}.tag(row.kind)
	switch {
	case row.text != "":
		return kind + " " + row.text
	case row.name != "":
		return kind + " " + row.name
	}
	return kind
}

func (a *App) traceToolContent(c traceColors, row traceRow) {
	request := ui.Row().Style(
		s.Width(s.Percent(32)), s.MinWidth(180), s.MaxWidth(480), s.NoShrink(true),
		s.Gap(7), s.Align(s.Center), s.Overflow(s.Clip),
	)
	request.Children(func() {
		traceText(row.name, 12, s.Weight(400), 1.5, c.primary, true, 1).Style(s.NoShrink(true))
		if row.args != "" {
			traceText(row.args, 12, s.Weight(400), 1.5, c.secondary, true, 1).Style(s.Grow(1))
		}
	})
	resultColor := c.secondary
	if row.isError {
		resultColor = c.error
	}
	if row.noOutput {
		resultColor = c.caption
	}
	result := ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(8))
	result.Children(func() {
		traceText("→", 12, s.Weight(400), 1.5, c.caption, true, 1)
		text := row.result
		if row.noOutput {
			text = locales.WbTraceNoOutput()
		}
		traceText(text, 12, s.Weight(400), 1.5, resultColor, true, 1).Style(s.Grow(1))
	})
}

// traceText is one styled run: the ledger's 12 px reading size, or a coded
// run in the theme's code family.
func traceText(text string, size float32, weight s.Weight, lineHeight float32, color s.Color, code bool, maxLines int) ui.Element {
	e := ui.Text(text).Style(
		s.FontSize(size), s.FontWeight(weight), s.LineHeight(lineHeight), s.TextColor(color),
	)
	if code {
		e = e.Style(s.Font(theme.T().Fonts.Code))
	}
	if maxLines > 0 {
		e = e.Style(s.MaxLines(maxLines))
	}
	return e
}

// iconSearch is the toolbar's magnifier, the harness's one-pixel outline
// search at 11 DIP.
func iconSearch(color s.Color) string {
	return `<svg width="11" height="11" viewBox="0 0 16 16" fill="none" ` +
		`stroke="` + traceHex(color) + `" stroke-width="1.2" stroke-linecap="round">` +
		`<circle cx="7" cy="7" r="4.75"/><path d="M10.5 10.5 13.75 13.75"/></svg>`
}

func traceHex(c s.Color) string {
	const hex = "0123456789abcdef"
	return "#" + string([]byte{
		hex[c.R>>4], hex[c.R&15], hex[c.G>>4], hex[c.G&15], hex[c.B>>4], hex[c.B&15],
	})
}

// traceMessageParts keeps the model's thinking and answer apart for the
// inspector. Whitespace and paragraph breaks survive; the ledger's one-line
// summary is traceMessageText.
func traceMessageParts(parts []core.Part) (thinking, text string) {
	var think, answer []string
	for _, part := range parts {
		switch part.Kind {
		case core.PartReasoning:
			if strings.TrimSpace(part.Text) != "" {
				think = append(think, part.Text)
			}
		case core.PartText:
			if strings.TrimSpace(part.Text) != "" {
				answer = append(answer, part.Text)
			}
		}
	}
	return strings.Join(think, "\n\n"), strings.Join(answer, "\n\n")
}

// traceToolStatus maps a tool event's status onto the inspector's three states.
func traceToolStatus(status string) string {
	switch status {
	case "", "ok", "completed":
		return "completed"
	case "running":
		return "running"
	default:
		return "failed"
	}
}

func traceMessageText(parts []core.Part) string {
	var text []string
	for _, part := range parts {
		if part.Kind == core.PartText && strings.TrimSpace(part.Text) != "" {
			text = append(text, part.Text)
		}
	}
	return traceOneLine(strings.Join(text, " "))
}

func traceResultText(m *core.MessageData) string {
	if m == nil {
		return ""
	}
	return traceMessageText(m.Message.Parts)
}

func traceOneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func traceCompactJSON(raw json.RawMessage) string {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return ""
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return traceOneLine(text)
	}
	// The harness shows a collapsed pretty-printed payload, so the separators
	// keep one space; strings keep theirs.
	var out strings.Builder
	inString, escape := false, false
	for _, b := range compact.Bytes() {
		out.WriteByte(b)
		if inString {
			switch {
			case escape:
				escape = false
			case b == '\\':
				escape = true
			case b == '"':
				inString = false
			}
			continue
		}
		switch b {
		case '"':
			inString = true
		case ':', ',':
			out.WriteByte(' ')
		}
	}
	return out.String()
}

func traceFields(fields ...string) string {
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if field == "" || strings.HasSuffix(field, "=") {
			continue
		}
		out = append(out, field)
	}
	return strings.Join(out, " · ")
}

func traceInteraction(v core.Interaction) string {
	switch v.Kind {
	case core.InteractionApproval:
		var req core.ApprovalRequest
		_ = json.Unmarshal(v.Payload, &req)
		return traceFields("approval", strconv.Itoa(len(req.Items))+" items asked")
	case core.InteractionQuestion:
		var req core.QuestionRequest
		_ = json.Unmarshal(v.Payload, &req)
		return traceFields("question", traceOneLine(req.Question))
	}
	return string(v.Kind)
}
