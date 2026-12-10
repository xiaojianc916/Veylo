package app

import (
	"encoding/json"
	"testing"
	"time"

	"veylo/internal/agent/core"
)

func traceEvent(t *testing.T, typ core.SessionEventType, at time.Time, payload any) core.SessionEvent {
	t.Helper()
	var raw json.RawMessage
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		raw = data
	}
	return core.SessionEvent{Type: typ, At: at, Payload: raw}
}

func traceMessageData(parts ...core.Part) core.MessageData {
	return core.MessageData{Message: core.Message{Parts: parts}}
}

func traceTextPart(text string) core.Part {
	return core.Part{Kind: core.PartText, Text: text}
}

// TestBuildTraceMapsToolCallsOntoAssistantRows checks the projection the
// ledger relies on: a tool row comes from the assistant's call, keeps the
// model's order, then takes its result and timing from the finished event.
func TestBuildTraceMapsToolCallsOntoAssistantRows(t *testing.T) {
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	call := core.ToolCall{ID: "c1", Name: "shell", Args: json.RawMessage(`{"command":"echo hi"}`)}
	events := []core.SessionEvent{
		traceEvent(t, core.TypeSessionCreated, base, core.SessionCreatedData{Thread: "t1", Workspace: "D:\\x"}),
		traceEvent(t, core.TypeTurnStarted, base.Add(time.Second), core.TurnStartedData{Model: "m"}),
		traceEvent(t, core.TypeMessageUser, base.Add(2*time.Second), traceMessageData(traceTextPart("run it"))),
		traceEvent(t, core.TypeMessageAssistant, base.Add(4*time.Second), traceMessageData(
			traceTextPart("running"), core.Part{Kind: core.PartToolCall, Call: &call},
		)),
		traceEvent(t, core.TypeToolStarted, base.Add(4*time.Second), core.ToolStartedData{Call: "c1", Name: "shell"}),
		traceEvent(t, core.TypeToolFinished, base.Add(5*time.Second), core.ToolFinishedData{
			Call: "c1", Name: "shell", Status: "ok",
			Result: &core.MessageData{Message: core.Message{Parts: []core.Part{traceTextPart("hi\n")}}},
		}),
		traceEvent(t, core.TypeMessageAssistant, base.Add(6*time.Second), traceMessageData(traceTextPart("done"))),
		traceEvent(t, core.TypeTurnEnded, base.Add(6*time.Second), core.TurnEndedData{Status: "completed"}),
	}

	led := buildTrace(events)
	if len(led.rows) != 5 {
		t.Fatalf("rows = %d, want 5", len(led.rows))
	}
	want := []traceKind{traceSystem, traceUser, traceMessage, traceTool, traceMessage}
	for i, kind := range want {
		if led.rows[i].kind != kind {
			t.Fatalf("row %d kind = %d, want %d", i, led.rows[i].kind, kind)
		}
	}
	tool := led.rows[3]
	if tool.name != "shell" || tool.args != `{"command": "echo hi"}` {
		t.Fatalf("tool row = %+v", tool)
	}
	if !tool.hasResult || tool.result != "hi" || tool.noOutput || tool.isError {
		t.Fatalf("tool result = %+v", tool)
	}
	if !tool.start.Equal(base.Add(4*time.Second)) || !tool.end.Equal(base.Add(5*time.Second)) {
		t.Fatalf("tool timing = %v..%v", tool.start, tool.end)
	}
	if tool.request {
		t.Fatal("the assistant message carries the request dot, not the tool")
	}
	if led.rows[2].group != tool.group || tool.group == 0 {
		t.Fatalf("group = %d/%d, want the assistant's group", led.rows[2].group, tool.group)
	}
	if led.rows[3].turn != 1 || led.rows[0].turn != 0 {
		t.Fatalf("turns = %d/%d", led.rows[3].turn, led.rows[0].turn)
	}

	if len(led.spans) != len(led.rows) {
		t.Fatalf("spans = %d, want %d", len(led.spans), len(led.rows))
	}
	wantLanes := []int{0, 0, 1, 2, 1}
	for i, lane := range wantLanes {
		if led.spans[i].lane != lane {
			t.Fatalf("span %d lane = %d, want %d", i, led.spans[i].lane, lane)
		}
	}
}

// TestBuildTraceMarksRequestOnFirstRow checks the boundary dot when the
// assistant answer is tool-call only: the first tool row starts the request.
func TestBuildTraceMarksRequestOnFirstRow(t *testing.T) {
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	call := core.ToolCall{ID: "c1", Name: "glob", Args: json.RawMessage(`{"pattern":"*.go"}`)}
	led := buildTrace([]core.SessionEvent{
		traceEvent(t, core.TypeTurnStarted, base, core.TurnStartedData{}),
		traceEvent(t, core.TypeMessageAssistant, base.Add(time.Second), traceMessageData(
			core.Part{Kind: core.PartToolCall, Call: &call},
		)),
	})
	if len(led.rows) != 1 || led.rows[0].kind != traceTool || !led.rows[0].request {
		t.Fatalf("rows = %+v", led.rows)
	}
}

// TestTraceDisplayFolds checks the three toolbar folds and the live search:
// turns fold into one summary line, calls fold under their assistant, and
// subcalls drop out.
func TestTraceDisplayFolds(t *testing.T) {
	rows := []traceRow{
		{kind: traceUser, text: "one", turn: 1},
		{kind: traceMessage, text: "answer", turn: 1, group: 1},
		{kind: traceTool, name: "shell", turn: 1, group: 1},
		{kind: traceTool, name: "glob", turn: 1, group: 1},
		{kind: traceSubTool, name: "subagent", turn: 1},
		{kind: traceUser, text: "two", turn: 2},
	}
	if got := traceDisplay(rows, "", false, false, false); len(got) != 6 {
		t.Fatalf("plain = %d entries, want 6", len(got))
	}
	turns := traceDisplay(rows, "", true, false, false)
	if len(turns) != 2 || turns[0].summary == "" || turns[1].summary == "" {
		t.Fatalf("turn fold = %+v", turns)
	}
	calls := traceDisplay(rows, "", false, true, false)
	if len(calls) != 5 {
		t.Fatalf("call fold = %d entries, want 5", len(calls))
	}
	if calls[2].summary == "" {
		t.Fatalf("no call summary: %+v", calls)
	}
	subs := traceDisplay(rows, "", false, false, true)
	if len(subs) != 5 {
		t.Fatalf("subcall fold = %d entries, want 5", len(subs))
	}
	search := traceDisplay(rows, "glob", false, false, false)
	if len(search) != 1 || search[0].row.name != "glob" {
		t.Fatalf("search = %+v", search)
	}
}

// TestTraceBarsSequence pins the harness's sequence geometry: equal slots
// with a two DIP gap between neighbours.
func TestTraceBarsSequence(t *testing.T) {
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	spans := make([]traceSpan, 4)
	for i := range spans {
		spans[i] = traceSpan{start: base.Add(time.Duration(i) * time.Second), end: base.Add(time.Duration(i) * time.Second)}
	}
	bars := traceBars(spans, 400, false)
	for i, bar := range bars {
		wantX := float32(i)*100 + 1
		if bar.x != wantX || bar.w != 98 {
			t.Fatalf("bar %d = %+v, want x %v w 98", i, bar, wantX)
		}
	}
}

// TestTraceBarsActualClosesIdle checks the 时长 projection: a one second gap
// between operations disappears, so two equal operations split the track.
func TestTraceBarsActualClosesIdle(t *testing.T) {
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	spans := []traceSpan{
		{start: base, end: base.Add(100 * time.Millisecond)},
		{start: base.Add(time.Second), end: base.Add(1100 * time.Millisecond)},
	}
	bars := traceBars(spans, 200, true)
	if bars[0].x != 0 || bars[0].w != 100 {
		t.Fatalf("first = %+v, want x 0 w 100", bars[0])
	}
	if bars[1].x != 100 || bars[1].w != 100 {
		t.Fatalf("second = %+v, want x 100 w 100", bars[1])
	}
}
