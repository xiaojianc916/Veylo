// Package core holds the provider- and UI-neutral primitives of the agent
// runtime: branded ids, the append-only session event vocabulary, the event
// reducer, the turn state machine, and the tool scheduler.
//
// It mirrors the layering of ZCode's `packages/contracts` + `packages/core`
// agent modules. Nothing in this package imports a provider, a store, or the
// desktop app; everything above depends on it, never the other way around.
package core

import "poietica/internal/domain"

// SessionID identifies one conversation. It is a thread id in Poietica's
// terms, but the runtime uses the ZCode name so the mapping stays obvious.
type SessionID string

// TurnID identifies one user-visible request/response cycle.
type TurnID string

// EventID identifies one immutable session event.
type EventID string

// TraceID follows one operation across model calls, tools, hooks, and
// subagents. A parent turn and all of its children share it.
type TraceID string

// ToolCallID identifies one model-requested tool invocation.
type ToolCallID string

// NewSessionID returns a new session id.
func NewSessionID() SessionID { return SessionID(domain.NewID("sess")) }

// NewTurnID returns a new turn id.
func NewTurnID() TurnID { return TurnID(domain.NewID("turn")) }

// NewEventID returns a new event id.
func NewEventID() EventID { return EventID(domain.NewID("ev")) }

// NewTraceID returns a new trace id.
func NewTraceID() TraceID { return TraceID(domain.NewID("trace")) }

// NewToolCallID returns a new tool call id.
func NewToolCallID() ToolCallID { return ToolCallID(domain.NewID("call")) }

// NewID returns a prefixed id for auxiliary records (checkpoints, rules,
// background tasks) that are not one of the branded runtime ids.
func NewID(prefix string) string { return domain.NewID(prefix) }

// S converts the branded session id to a plain string.
func (id SessionID) S() string { return string(id) }

// S converts the branded turn id to a plain string.
func (id TurnID) S() string { return string(id) }

// S converts the branded event id to a plain string.
func (id EventID) S() string { return string(id) }

// S converts the branded trace id to a plain string.
func (id TraceID) S() string { return string(id) }

// S converts the branded tool call id to a plain string.
func (id ToolCallID) S() string { return string(id) }
