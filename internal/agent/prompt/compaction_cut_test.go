package prompt

import (
	"context"
	"strings"
	"testing"

	"veylo/internal/agent/core"
)

func toolCallMessage(id string) core.Message {
	return core.Message{Role: core.RoleAssistant, Parts: []core.Part{{
		Kind: core.PartToolCall,
		Call: &core.ToolCall{ID: core.CallID(id), Name: "shell"},
	}}}
}

func toolResultMessage(id, text string) core.Message {
	return core.Message{Role: core.RoleTool, Parts: []core.Part{{
		Kind: core.PartToolResult,
		Result: &core.ToolResult{CallID: core.CallID(id),
			Content: []core.Part{{Kind: core.PartText, Text: text}}},
	}}}
}

func userMessage(text string) core.Message {
	return core.Message{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: text}}}
}

// TestNormalizeCutKeepsToolUnits covers the invariant: a cut never separates a
// call from its result, in either direction.
func TestNormalizeCutKeepsToolUnits(t *testing.T) {
	messages := []core.Message{
		userMessage("first"),
		toolCallMessage("a"),
		toolResultMessage("a", "result a"),
		userMessage("second"),
		toolCallMessage("b"),
		toolResultMessage("b", "result b"),
	}
	cases := []struct{ cut, want int }{
		{2, 1}, // on a result: keep the whole exchange
		{1, 1}, // already on the call
		{3, 3}, // a user boundary is untouched
		{5, 4},
		{0, 0},
		{6, 6},
	}
	for _, c := range cases {
		if got := normalizeCut(messages, c.cut); got != c.want {
			t.Fatalf("normalizeCut(%d) = %d, want %d", c.cut, got, c.want)
		}
	}
	// A message that carries its own call and result is a whole unit, so a cut
	// before it is safe even though it contains tool output.
	merged := []core.Message{
		userMessage("q"),
		{Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartToolCall, Call: &core.ToolCall{ID: "m", Name: "read"}},
			{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: "m",
				Content: []core.Part{{Kind: core.PartText, Text: "body"}}}},
		}},
		userMessage("next"),
	}
	if got := normalizeCut(merged, 1); got != 1 {
		t.Fatalf("merged unit cut = %d, want 1", got)
	}
	// A history that opens with results has nothing to summarize before them,
	// so the cut moves past the exchange instead of collapsing to zero.
	leading := []core.Message{
		toolResultMessage("a", strings.Repeat("x", 100)),
		toolResultMessage("b", "result b"),
		userMessage("after"),
	}
	if got := normalizeCut(leading, 1); got != 2 {
		t.Fatalf("leading results cut = %d, want 2", got)
	}
}

// TestCompactNeverSplitsAToolExchange drives the same rule through Compact: the
// request handed to the summarizer must end at a boundary, and the kept tail
// must start with the call whose results it carries.
func TestCompactNeverSplitsAToolExchange(t *testing.T) {
	big := strings.Repeat("line\n", 2000)
	messages := []core.Message{
		userMessage(big),
		toolCallMessage("a"),
		toolResultMessage("a", big),
		toolCallMessage("b"),
		toolResultMessage("b", big),
	}
	var sent []core.Message
	sum := func(_ context.Context, req CompactRequest) (string, core.TokenUsage, error) {
		sent = req.Messages
		return "summary", core.TokenUsage{}, nil
	}
	summary, err := Compact(context.Background(), messages, CompactOptions{
		Seqs:       []uint64{1, 2, 3, 4, 5},
		KeepTokens: 1,
	}, sum)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Text != "summary" {
		t.Fatalf("summary = %q", summary.Text)
	}
	// The summarizer saw a prefix that ends at a message boundary, never on a
	// bare result with its call left behind.
	if n := len(sent); n > 0 {
		last := sent[n-1]
		if last.Role == core.RoleTool {
			t.Fatalf("summarized prefix ends on a tool result")
		}
	}
	// The kept tail keeps whole exchanges: its first message is a call or a
	// user turn, never an orphan result.
	if kept := summary.Messages; len(kept) > 1 {
		first := kept[1] // kept[0] is the summary itself
		if first.Role == core.RoleTool {
			t.Fatalf("kept suffix starts with an orphan tool result")
		}
	}
}
