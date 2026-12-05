package core

import (
	"sort"

	"poietica/internal/domain"
)

// partRank is the provider-visible order of assistant blocks. Reasoning and
// text precede tool calls; tool results are not part of an assistant message
// but keep a terminal rank so mixed histories stay sane.
func partRank(kind domain.PartKind) int {
	switch kind {
	case domain.PartReasoning:
		return 0
	case domain.PartText:
		return 1
	case domain.PartToolCall:
		return 2
	case domain.PartError:
		return 3
	case domain.PartToolResult:
		return 4
	default:
		return 5
	}
}

// OrderAssistantParts returns a stable, provider-safe ordering of one
// assistant message's parts. Tool calls keep their relative order, which is
// what tool-call indexes refer to.
func OrderAssistantParts(parts []domain.Part) []domain.Part {
	out := append([]domain.Part(nil), parts...)
	sort.SliceStable(out, func(i, j int) bool {
		return partRank(out[i].Kind) < partRank(out[j].Kind)
	})
	return out
}

// ToolCallIndex maps call ids to their position in parts.
func ToolCallIndex(parts []domain.Part) map[string]int {
	out := map[string]int{}
	for i, p := range parts {
		if p.Kind == domain.PartToolCall && p.ToolCall != nil && p.ToolCall.ID != "" {
			out[p.ToolCall.ID] = i
		}
	}
	return out
}

// ToolResultIndex maps call ids to the position of their result parts.
func ToolResultIndex(parts []domain.Part) map[string]int {
	out := map[string]int{}
	for i, p := range parts {
		if p.Kind == domain.PartToolResult && p.ToolCallID != "" {
			out[p.ToolCallID] = i
		}
	}
	return out
}
