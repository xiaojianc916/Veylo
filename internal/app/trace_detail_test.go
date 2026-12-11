package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/assets"
	"veylo/internal/agent/core"
	"veylo/internal/locales"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/uitest"
)

// TestBuildTraceRequestDetail checks the inspector's projection: one assistant
// message carries the request number, its step, the provider's usage and
// timing, the thought and answer apart, and links to the calls of its request.
func TestBuildTraceRequestDetail(t *testing.T) {
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	call := core.ToolCall{ID: "c1", Name: "shell", Args: []byte(`{"command":"echo hi"}`)}
	started := base.Add(2 * time.Second)
	first := started.Add(884 * time.Millisecond)
	done := started.Add(5390 * time.Millisecond)

	assistant := traceEvent(t, core.TypeMessageAssistant, done, core.MessageData{
		Message: core.Message{Parts: []core.Part{
			{Kind: core.PartReasoning, Text: "first think"},
			{Kind: core.PartText, Text: "the answer"},
			{Kind: core.PartToolCall, Call: &call},
		}},
		Trace: &core.MessageTrace{
			StartedAt: started, FirstTokenAt: first, CompletedAt: done,
			Usage: core.TokenUsage{OutputTokens: 323, ReasoningTokens: 115}, UsageReported: true,
		},
	})
	assistant.Step = 2
	events := []core.SessionEvent{
		traceEvent(t, core.TypeTurnStarted, base, core.TurnStartedData{}),
		traceEvent(t, core.TypeMessageUser, started, traceMessageData(traceTextPart("go"))),
		assistant,
		traceEvent(t, core.TypeToolStarted, started, core.ToolStartedData{Call: "c1", Name: "shell"}),
		traceEvent(t, core.TypeToolFinished, done, core.ToolFinishedData{
			Call: "c1", Name: "shell", Status: "ok",
			Result: &core.MessageData{Message: core.Message{Parts: []core.Part{traceTextPart("hi")}}},
		}),
	}

	led := buildTrace(events)
	var message, tool *traceRow
	for i := range led.rows {
		switch led.rows[i].kind {
		case traceMessage:
			message = &led.rows[i]
		case traceTool:
			tool = &led.rows[i]
		}
	}
	if message == nil || tool == nil {
		t.Fatalf("rows = %+v", led.rows)
	}
	if message.requestNo != 1 || message.step != 3 || message.turn != 1 {
		t.Fatalf("message location = request %d, turn %d, step %d", message.requestNo, message.turn, message.step)
	}
	detail := message.detail
	if detail == nil {
		t.Fatal("message has no detail")
	}
	if detail.usage.OutputTokens != 323 || detail.usage.ReasoningTokens != 115 || !detail.usageReported {
		t.Fatalf("usage = %+v reported %v", detail.usage, detail.usageReported)
	}
	if !detail.startedAt.Equal(started) || !detail.firstTokenAt.Equal(first) || !detail.completedAt.Equal(done) {
		t.Fatalf("timing = %v %v %v", detail.startedAt, detail.firstTokenAt, detail.completedAt)
	}
	if detail.thinking != "first think" || detail.output != "the answer" {
		t.Fatalf("content = %q / %q", detail.thinking, detail.output)
	}
	if len(detail.callRows) != 1 || led.rows[detail.callRows[0]].call != "c1" {
		t.Fatalf("call rows = %+v", detail.callRows)
	}
	if tool.detail == nil || tool.detail.status != "completed" || tool.result != "hi" {
		t.Fatalf("tool detail = %+v", tool.detail)
	}
	if tool.requestNo != message.requestNo || tool.step != message.step {
		t.Fatalf("tool location = request %d step %d", tool.requestNo, tool.step)
	}
	if len(tool.raw) == 0 || tool.eventType != core.TypeToolFinished {
		t.Fatalf("tool raw = %s / %s", tool.raw, tool.eventType)
	}
}

// TestTraceRowOpensInspector clicks a ledger row and checks the inspector's
// 概述 fields and the 请求计时 section appear beside the ledger.
func TestTraceRowOpensInspector(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	shown := theme.NewResolver(reg).Resolve(theme.Inputs{Mode: theme.ModeDark})

	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	assistant := traceEvent(t, core.TypeMessageAssistant, base.Add(5*time.Second), core.MessageData{
		Message: core.Message{Model: "m", Parts: []core.Part{traceTextPart("the answer")}},
		Trace: &core.MessageTrace{
			StartedAt: base.Add(time.Second), FirstTokenAt: base.Add(2 * time.Second), CompletedAt: base.Add(5 * time.Second),
			Usage: core.TokenUsage{OutputTokens: 12, ReasoningTokens: 4}, UsageReported: true,
		},
	})
	led := buildTrace([]core.SessionEvent{
		traceEvent(t, core.TypeTurnStarted, base, core.TurnStartedData{}),
		traceEvent(t, core.TypeMessageUser, base.Add(time.Second), traceMessageData(traceTextPart("go"))),
		assistant,
	})
	a := traceTestApp()

	tt := uitest.New(t, func() {
		theme.Enter(shown)
		defer theme.Exit()
		ui.Column().Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).Children(func() {
			a.traceSurface(led, 0)
		})
	}, 1000, 700)
	tt.Frame()
	if err := tt.Click("the answer"); err != nil {
		ids := tt.Texts()
		t.Fatalf("click row: %v; texts = %v", err, ids)
	}
	tt.Frame()
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		locales.WbTraceTabSummary(), locales.WbTraceDetailStatus(), locales.WbTraceDetailToken(),
		locales.WbTraceDetailTiming(), "12 tok", "4 tok",
	} {
		if !strings.Contains(texts, want) {
			t.Fatalf("inspector missing %q in:\n%s", want, texts)
		}
	}
}

// traceTestApp makes the trajectory signals a surface binds to.
func traceTestApp() *App {
	a := &App{}
	a.traceQuery = ui.NewSignal("")
	a.traceActual = ui.NewSignal(false)
	a.traceTurns = ui.NewSignal(false)
	a.traceCalls = ui.NewSignal(false)
	a.traceSubs = ui.NewSignal(false)
	a.traceMode = ui.NewSignal("chat")
	a.traceSel = ui.NewSignal(-1)
	a.traceTab = ui.NewSignal(traceTabOverview)
	a.traceThink = ui.NewSignal(true)
	a.traceScroll = ui.NewScrollState()
	return a
}
