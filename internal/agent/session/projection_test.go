package session

import (
	"strings"
	"testing"

	"veylo/internal/agent/core"
)

// TestProjectionReducer is the table for the pure reducer: given a log, the
// transcript, model history, pending interactions and tool status after it.
func TestProjectionReducer(t *testing.T) {
	user := core.Message{ID: "u1", Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "hello"}}}
	reply := core.Message{
		ID: "a1", Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartText, Text: "calling"},
			{Kind: core.PartToolCall, Call: &core.ToolCall{ID: "c1", Name: "read", Args: []byte(`{"path":"a"}`)}},
		},
	}
	result := &core.ToolResult{CallID: "c1", Content: []core.Part{{Kind: core.PartText, Text: "content"}}}
	question := core.Interaction{ID: "i1", Kind: core.InteractionQuestion, Payload: []byte(`{"question":"q?"}`)}
	plan := core.Interaction{ID: "i2", Kind: core.InteractionPlanReview, Payload: []byte(`{"plan":"p"}`)}

	tests := []struct {
		name string
		seq  []core.SessionEvent
		want func(t *testing.T, p Projection)
	}{
		{
			name: "transcript and history keep user and assistant text",
			seq: []core.SessionEvent{
				ev(1, core.TypeMessageUser, must(core.MessageData{Message: user})),
				ev(2, core.TypeMessageAssistant, must(core.MessageData{Message: reply})),
			},
			want: func(t *testing.T, p Projection) {
				if len(p.Messages) != 2 || len(p.History) != 2 {
					t.Fatalf("messages=%d history=%d", len(p.Messages), len(p.History))
				}
				if p.History[1].Parts[0].Text != "calling" {
					t.Fatalf("history = %+v", p.History)
				}
			},
		},
		{
			name: "tool result is attached after its call",
			seq: []core.SessionEvent{
				ev(1, core.TypeMessageUser, must(core.MessageData{Message: user})),
				ev(2, core.TypeMessageAssistant, must(core.MessageData{Message: reply})),
				ev(3, core.TypeToolFinished, must(core.ToolFinishedData{
					Call: "c1", Name: "read", Status: "ok", Executed: core.ExecutedYes,
					Result: &core.MessageData{Message: core.Message{Role: core.RoleTool, Parts: result.Content}},
				})),
			},
			want: func(t *testing.T, p Projection) {
				var found *core.ToolResult
				for _, part := range p.Messages[1].Parts {
					if part.Kind == core.PartToolResult {
						found = part.Result
					}
				}
				if found == nil || found.CallID != "c1" {
					t.Fatalf("tool result not attached: %+v", p.Messages[1].Parts)
				}
				if p.ToolStatus["c1"] != "ok" {
					t.Fatalf("status = %v", p.ToolStatus)
				}
			},
		},
		{
			name: "expired question stays answerable, expired approval does not",
			seq: []core.SessionEvent{
				ev(1, core.TypeInteractionRequested, must(core.InteractionRequestedData{Interaction: question})),
				ev(2, core.TypeInteractionResolved, must(core.InteractionResolvedData{ID: "i1", By: "expired"})),
				ev(3, core.TypeInteractionRequested, must(core.InteractionRequestedData{Interaction: core.Interaction{
					ID: "i3", Kind: core.InteractionApproval,
				}})),
				ev(4, core.TypeInteractionResolved, must(core.InteractionResolvedData{ID: "i3", By: "expired"})),
				ev(5, core.TypeInteractionRequested, must(core.InteractionRequestedData{Interaction: plan})),
				ev(6, core.TypeInteractionResolved, must(core.InteractionResolvedData{ID: "i2", By: "expired"})),
			},
			want: func(t *testing.T, p Projection) {
				if len(p.Pending) != 2 {
					t.Fatalf("pending = %+v", p.Pending)
				}
				for _, in := range p.Pending {
					if !in.Expired {
						t.Fatalf("expired flag missing: %+v", in)
					}
				}
			},
		},
		{
			name: "compact boundary changes history, not the transcript",
			seq: []core.SessionEvent{
				ev(1, core.TypeMessageUser, must(core.MessageData{Message: user})),
				ev(2, core.TypeMessageAssistant, must(core.MessageData{Message: reply})),
				ev(3, core.TypeCompactBoundary, must(core.CompactBoundaryData{UptoSeq: 1, Summary: "earlier"})),
			},
			want: func(t *testing.T, p Projection) {
				if len(p.Messages) != 2 {
					t.Fatalf("transcript lost history: %d", len(p.Messages))
				}
				if len(p.History) != 2 || p.History[0].Role != core.RoleSystem {
					t.Fatalf("history = %+v", p.History)
				}
				if p.CompactedUpto != 1 || p.Summary != "earlier" {
					t.Fatalf("compact = %d %q", p.CompactedUpto, p.Summary)
				}
			},
		},
		{
			name: "subagent report becomes a tainted history message",
			seq: []core.SessionEvent{
				ev(1, core.TypeSubagentReport, must(core.SubagentReportData{
					Child: "s2", Agent: "explore", Status: "completed",
					Report: "found it in main.go", Footer: "[agent explore]",
				})),
			},
			want: func(t *testing.T, p Projection) {
				if len(p.Messages) != 1 || len(p.History) != 1 {
					t.Fatalf("messages=%d history=%d", len(p.Messages), len(p.History))
				}
				m := p.History[0]
				if !m.Tainted || m.Role != core.RoleSystem {
					t.Fatalf("report message = %+v", m)
				}
				text := m.Parts[0].Text
				if !strings.Contains(text, "found it in main.go") || !strings.Contains(text, "[agent explore]") {
					t.Fatalf("report text = %q", text)
				}
			},
		},
		{
			name: "turn ended records status",
			seq: []core.SessionEvent{
				ev(1, core.TypeTurnEnded, must(core.TurnEndedData{Status: "failed", Reason: "boom", Code: "auth"})),
			},
			want: func(t *testing.T, p Projection) {
				if p.TurnStatus != "failed" || p.TurnReason != "boom" || p.TurnCode != "auth" || p.Running {
					t.Fatalf("turn = %+v", p)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newProjState()
			for _, e := range tt.seq {
				p.reduce(e)
			}
			tt.want(t, p.snapshot())
		})
	}
}

func ev(seq uint64, typ core.SessionEventType, payload []byte) core.SessionEvent {
	return core.SessionEvent{Seq: seq, Type: typ, V: 1, Payload: payload}
}
