package runtime

import (
	"strings"

	"poietica/internal/agent/providers"
	"poietica/internal/domain"
)

// History is the cache-aware conversation projection used for provider
// requests. It mirrors ZCode's MessageHistory: messages accumulate, the
// prefix that was already sent can be marked cached, and tool calls/results
// stay paired.
type History struct {
	messages    []providers.Message
	cachedCount int
}

// NewHistory sanitizes stored messages and converts them.
func NewHistory(msgs []domain.Message) *History {
	return &History{messages: ToProviderMessages(SanitizeMessages(msgs))}
}

// Messages returns the provider-visible messages.
func (h *History) Messages() []providers.Message {
	return h.messages
}

// Len returns the message count.
func (h *History) Len() int { return len(h.messages) }

// AddUser appends a user message.
func (h *History) AddUser(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	h.messages = append(h.messages, providers.Message{Role: "user", Content: text})
}

// AddAssistant appends an assistant message, optionally with tool calls.
func (h *History) AddAssistant(text string, calls []providers.ToolCall) {
	if strings.TrimSpace(text) == "" && len(calls) == 0 {
		return
	}
	h.messages = append(h.messages, providers.Message{Role: "assistant", Content: text, ToolCalls: calls})
}

// AddToolResult appends one tool result.
func (h *History) AddToolResult(callID, name, content string) {
	h.messages = append(h.messages, providers.Message{
		Role: "tool", Content: content, ToolCallID: callID, Name: name,
	})
}

// AddSystem appends runtime context. It is a user message so every provider
// adapter accepts it.
func (h *History) AddSystem(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	h.messages = append(h.messages, providers.Message{Role: "user", Content: text})
}

// CachedCount is the number of messages believed to be in the provider cache.
func (h *History) CachedCount() int { return h.cachedCount }

// SetCachedCount records a cache prefix length.
func (h *History) SetCachedCount(n int) {
	if n < 0 {
		n = 0
	}
	if n > len(h.messages) {
		n = len(h.messages)
	}
	h.cachedCount = n
}

// EstimateTokens is a local estimate for budget checks.
func (h *History) EstimateTokens() int {
	n := 0
	for _, m := range h.messages {
		n += 8 + (len([]rune(m.Content))+2)/3
		for _, c := range m.ToolCalls {
			n += 8 + (len([]rune(c.Name+c.Arguments))+2)/3
		}
	}
	return n
}

// SanitizeMessages removes dangling tool calls and orphaned tool results so a
// resumed or compacted history is always a valid provider chain.
func SanitizeMessages(msgs []domain.Message) []domain.Message {
	callIDs := map[string]bool{}
	resultIDs := map[string]bool{}
	for _, m := range msgs {
		for _, call := range m.ToolCalls() {
			if call.ID != "" {
				callIDs[call.ID] = true
			}
		}
		for _, p := range m.Parts {
			if p.Kind == domain.PartToolResult && p.ToolCallID != "" {
				resultIDs[p.ToolCallID] = true
			}
		}
	}
	out := make([]domain.Message, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case domain.RoleAssistant:
			var parts []domain.Part
			for _, p := range m.Parts {
				if p.Kind == domain.PartToolCall && p.ToolCall != nil {
					if !resultIDs[p.ToolCall.ID] {
						continue
					}
				}
				parts = append(parts, p)
			}
			if len(parts) == 0 {
				continue
			}
			m.Parts = parts
			out = append(out, m)
		case domain.RoleTool:
			var parts []domain.Part
			for _, p := range m.Parts {
				if p.Kind == domain.PartToolResult && !callIDs[p.ToolCallID] {
					continue
				}
				parts = append(parts, p)
			}
			if len(parts) == 0 {
				continue
			}
			m.Parts = parts
			out = append(out, m)
		default:
			out = append(out, m)
		}
	}
	return out
}
