// Package providers adapts model APIs to one streaming event protocol.
package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"poietica/internal/domain"
)

// Message is one message in a provider request.
type Message struct {
	Role       string // system, user, assistant, tool
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
	Name       string
}

// ToolCall is a completed tool call in context.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// ToolSpec describes a tool to the model.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// Request is a provider-neutral model request.
type Request struct {
	Model       string
	System      string
	Messages    []Message
	Tools       []ToolSpec
	MaxTokens   int
	Temperature float64
	// ReasoningEffort asks a reasoning model for one of its levels ("low",
	// "high", "max"…), as the composer's rail picked it. Providers without
	// levels ignore it; the WorkBuddy proxy forwards it upstream.
	ReasoningEffort string
}

// EventType is one kind of stream event.
type EventType string

const (
	EventText          EventType = "text"
	EventReasoning     EventType = "reasoning"
	EventToolCallStart EventType = "tool_call_start"
	EventToolCallDelta EventType = "tool_call_delta"
	EventToolCallEnd   EventType = "tool_call_end"
	EventUsage         EventType = "usage"
	EventDone          EventType = "done"
	EventError         EventType = "error"
)

// Event is one streamed chunk.
type Event struct {
	Type           EventType
	Text           string
	Index          int
	ID             string
	Name           string
	ArgumentsDelta string
	Usage          *domain.Usage
	Err            error
}

// Client streams one request.
type Client interface {
	Stream(ctx context.Context, req Request) (<-chan Event, error)
}

// New returns a client for a profile.
func New(p domain.Profile) (Client, error) {
	switch p.Kind {
	case domain.ProfileDemo:
		return &demoClient{}, nil
	case domain.ProfileAnthropic:
		if strings.TrimSpace(p.APIKey) == "" {
			return nil, fmt.Errorf("profile %q has no API key", p.Name)
		}
		return &anthropicClient{profile: p}, nil
	case domain.ProfileOpenAI, "":
		if strings.TrimSpace(p.APIKey) == "" {
			return nil, fmt.Errorf("profile %q has no API key", p.Name)
		}
		return &openAIClient{profile: p}, nil
	default:
		return nil, fmt.Errorf("unknown provider kind %q", p.Kind)
	}
}

func endpoint(base, suffix string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = domain.ProfileOpenAI.DefaultBaseURL()
	}
	if strings.HasSuffix(base, suffix) {
		return base
	}
	return base + suffix
}

func send(ctx context.Context, ch chan<- Event, ev Event) bool {
	select {
	case ch <- ev:
		return true
	case <-ctx.Done():
		return false
	}
}
