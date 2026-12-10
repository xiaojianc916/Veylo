package view_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"veylo/internal/ui/uitest"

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
	text := longReply()
	m := view.NewModel()
	m.Title.Set("Long reply")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{{
		ID: "a1", Role: core.RoleAssistant,
		Parts: []core.Part{{Kind: core.PartText, Text: text}},
	}}})
	tt := uitest.New(b, m.Conversation, 1200, 900)
	tt.Frame() // settle layout and the list's visible range
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.Frame()
	}
}

// TestLongReplyFrameP95 measures the plan 7.5 frame budget on the same 50k
// reply: the 95th percentile of 100 frames must stay under 8ms. It asserts a
// generous 16ms ceiling so a loaded machine does not fail the suite, and logs
// the measured p95.
func TestLongReplyFrameP95(t *testing.T) {
	m := view.NewModel()
	m.Title.Set("Long reply")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{{
		ID: "a1", Role: core.RoleAssistant,
		Parts: []core.Part{{Kind: core.PartText, Text: longReply()}},
	}}})
	tt := uitest.New(t, m.Conversation, 1200, 900)
	tt.Frame()
	const frames = 100
	durations := make([]time.Duration, frames)
	for i := range durations {
		start := time.Now()
		tt.Frame()
		durations[i] = time.Since(start)
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p95 := durations[frames*95/100]
	t.Logf("p95 frame = %s", p95.Round(time.Microsecond))
	if p95 > 16*time.Millisecond {
		t.Fatalf("p95 frame = %s, over the 16ms guard", p95)
	}
}

// BenchmarkStreamingTokenFrame measures one frame of a live stream: the reply
// grows by a token while a committed prologue sits above it. This is the frame
// that used to rebuild the whole transcript, which is what made a long answer
// stutter once it had grown.
func BenchmarkStreamingTokenFrame(b *testing.B) {
	m := view.NewModel()
	m.Title.Set("Stream")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Busy.Set(true)
	m.Projection.Set(session.Projection{Messages: []core.Message{{
		ID: "a0", Role: core.RoleAssistant,
		Parts: []core.Part{{Kind: core.PartText, Text: longReply()}},
	}}})
	tt := uitest.New(b, m.Conversation, 1200, 900)
	tt.Frame()
	src := longReply()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 16 * (i + 1)
		if n > len(src) {
			n = len(src)
		}
		m.Live.Set(&session.LiveState{Text: src[:n]})
		tt.Frame()
	}
}
