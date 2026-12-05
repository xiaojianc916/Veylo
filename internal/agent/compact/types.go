// Package compact implements ZCode-style context management: local
// microcompaction of old tool output, automatic summary compaction at a token
// threshold, and manual/reactive triggers. It produces an explicit
// CompactBoundary so resume, rewind, and the UI can distinguish "summary
// covers this history" from "these messages are still live".
package compact

import (
	"context"
	"time"

	"poietica/internal/agent/providers"
)

// Trigger is why a compaction ran.
type Trigger string

const (
	TriggerAuto          Trigger = "auto"
	TriggerManual        Trigger = "manual"
	TriggerReactive      Trigger = "reactive"
	TriggerPartial       Trigger = "partial"
	TriggerSessionMemory Trigger = "session_memory"
)

// Config is the compaction policy. Zero values are filled with defaults.
type Config struct {
	Enabled                bool
	Threshold              float64 // fraction of the window that triggers auto compact
	BufferTokens           int     // headroom for the summary and next request
	ReservedOutputTokens   int     // max tokens the next model call may produce
	MaxSummaryTokens       int
	KeepRecentToolResults  int // microcompact keeps this many newest tool results
	PreserveRecentMessages int // full compact keeps at least this many messages
	MaxConsecutiveFailures int
	SummaryAttempts        int // auto compact summary attempts
}

// DefaultConfig returns ZCode's defaults.
func DefaultConfig() Config {
	return Config{
		Enabled:                true,
		Threshold:              0.85,
		BufferTokens:           20000,
		ReservedOutputTokens:   8000,
		MaxSummaryTokens:       4000,
		KeepRecentToolResults:  4,
		PreserveRecentMessages: 8,
		MaxConsecutiveFailures: 3,
		SummaryAttempts:        3,
	}
}

// Boundary marks the point where the active context stops being raw history.
// It is immutable once written to the event log.
type Boundary struct {
	ID             string    `json:"id"`
	SessionID      string    `json:"session_id"`
	TurnID         string    `json:"turn_id,omitempty"`
	Trigger        Trigger   `json:"trigger"`
	Summary        string    `json:"summary"`
	KeptFrom       int       `json:"kept_from"`
	DroppedThrough int       `json:"dropped_through"`
	MessagesBefore int       `json:"messages_before"`
	MessagesAfter  int       `json:"messages_after"`
	TokensBefore   int       `json:"tokens_before"`
	TokensAfter    int       `json:"tokens_after"`
	CreatedAt      time.Time `json:"created_at"`
}

// Result is the outcome of a compaction attempt.
type Result struct {
	Compacted      bool
	Boundary       *Boundary
	Messages       []providers.Message
	TokensBefore   int
	TokensAfter    int
	ClearedToolIDs []string
	KeptToolIDs    []string
	Summary        string
	Microcompacted bool
}

// Summarizer generates the compact summary. The runtime implements it with the
// compact model role; tests use a deterministic stub.
type Summarizer interface {
	Summarize(ctx context.Context, system, prompt string) (string, error)
}
