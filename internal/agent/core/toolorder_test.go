package core

import (
	"testing"

	"poietica/internal/domain"
)

func TestOrderAssistantParts(t *testing.T) {
	parts := []domain.Part{
		domain.ToolCallPart(domain.ToolCall{ID: "c1", Name: "read_file"}),
		domain.TextPart("text"),
		domain.ReasoningPart("think"),
		domain.ToolCallPart(domain.ToolCall{ID: "c2", Name: "write_file"}),
	}
	out := OrderAssistantParts(parts)
	if out[0].Kind != domain.PartReasoning || out[1].Kind != domain.PartText {
		t.Fatalf("order = %+v", out)
	}
	if out[2].ToolCall.ID != "c1" || out[3].ToolCall.ID != "c2" {
		t.Fatalf("tool order changed: %+v", out[2:])
	}
}

func TestToolIndexes(t *testing.T) {
	parts := []domain.Part{
		domain.ToolCallPart(domain.ToolCall{ID: "c1", Name: "read_file"}),
		{Kind: domain.PartToolResult, ToolCallID: "c1"},
	}
	if idx := ToolCallIndex(parts); idx["c1"] != 0 {
		t.Fatalf("call index = %v", idx)
	}
	if idx := ToolResultIndex(parts); idx["c1"] != 1 {
		t.Fatalf("result index = %v", idx)
	}
}
