package view_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/features/conversation/view"
)

// longReply builds the plan's V3 worst case: about 50k tokens of prose around
// 200 fenced code blocks, in one assistant message.
func longReply() string {
	var b strings.Builder
	prose := strings.Repeat("The change keeps the previous behaviour while moving it behind the new boundary. ", 7)
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "Section %d. %s\n\n", i, prose)
		fmt.Fprintf(&b, "```go\nfunc step%d(ctx context.Context) error {\n\treturn doWork(ctx, %d)\n}\n```\n\n", i, i)
	}
	return b.String()
}

// BenchmarkLongReplyFrame measures a whole conversation frame with a 50k-token
// reply: the timeline virtualizes the blocks, so only the visible rows build.
func BenchmarkLongReplyFrame(b *testing.B) {
	draft := ""
	text := longReply()
	m := &view.Model{
		Title: "Long reply", Draft: &draft, Mode: "auto", ModelName: "fake",
		List: &ui.ListState{FollowEnd: true},
		Projection: session.Projection{Messages: []core.Message{{
			ID: "a1", Role: core.RoleAssistant,
			Parts: []core.Part{{Kind: core.PartText, Text: text}},
		}}},
	}
	tt := ui.NewTester(m.Conversation, 1200, 900)
	tt.Frame() // settle layout and the list's visible range
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.Frame()
	}
}
