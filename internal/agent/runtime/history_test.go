package runtime

import (
	"errors"
	"testing"

	"poietica/internal/domain"
)

func TestSanitizeMessagesDropsOrphans(t *testing.T) {
	msgs := []domain.Message{
		{ID: "a", Role: domain.RoleAssistant, Parts: []domain.Part{
			domain.TextPart("hi"),
			domain.ToolCallPart(domain.ToolCall{ID: "c1", Name: "read_file"}),
			domain.ToolCallPart(domain.ToolCall{ID: "c2", Name: "write_file"}),
		}},
		{ID: "r", Role: domain.RoleTool, Parts: []domain.Part{
			{Kind: domain.PartToolResult, Text: "ok", ToolCallID: "c1", ToolName: "read_file"},
			{Kind: domain.PartToolResult, Text: "orphan", ToolCallID: "c9", ToolName: "x"},
		}},
		{ID: "o", Role: domain.RoleTool, Parts: []domain.Part{
			{Kind: domain.PartToolResult, Text: "orphan", ToolCallID: "c8"},
		}},
	}
	out := SanitizeMessages(msgs)
	if len(out) != 2 {
		t.Fatalf("out = %+v", out)
	}
	if len(out[0].ToolCalls()) != 1 || out[0].ToolCalls()[0].ID != "c1" {
		t.Fatalf("assistant calls = %+v", out[0].ToolCalls())
	}
	if len(out[1].Parts) != 1 || out[1].Parts[0].ToolCallID != "c1" {
		t.Fatalf("tool parts = %+v", out[1].Parts)
	}
}

func TestHistoryCachedCountAndTokens(t *testing.T) {
	h := NewHistory(nil)
	h.AddUser("hello")
	h.AddAssistant("hi", nil)
	if h.Len() != 2 {
		t.Fatalf("len = %d", h.Len())
	}
	h.SetCachedCount(10)
	if h.CachedCount() != 2 {
		t.Fatalf("cached = %d", h.CachedCount())
	}
	if h.EstimateTokens() <= 0 {
		t.Fatal("tokens should be positive")
	}
}

func TestIsContextOverflow(t *testing.T) {
	if !isContextOverflow(errors.New("maximum context length exceeded")) {
		t.Fatal("expected overflow")
	}
	if !isContextOverflow(errors.New("prompt is too long for the context window")) {
		t.Fatal("expected overflow")
	}
	if isContextOverflow(errors.New("rate limited")) {
		t.Fatal("rate limit is not overflow")
	}
}
