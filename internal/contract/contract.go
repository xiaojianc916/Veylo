// Package contract is the only place where two modules meet without importing
// each other.
//
// It holds exactly three kinds of thing: identifiers shared by several
// features, events of facts one feature wants others to notice, and capability
// interfaces one feature implements and another consumes. It depends on kit and
// the standard library and nothing else, so every layer may import it without
// creating a cycle.
//
// Ownership: each file names the module that owns it; only that module changes
// its types. An interface used by a single consumer lives in the consumer's
// package instead; it moves here when a second consumer appears.
package contract

import (
	"poietica/internal/kit/id"
)

// ThreadID identifies a conversation thread.
type ThreadID = id.ID

// WorkspaceID identifies an opened workspace.
type WorkspaceID = id.ID

// SessionID identifies an agent session. A thread has one root session.
type SessionID = id.ID

// InteractionID identifies a pending human interaction.
type InteractionID = id.ID

// NewThreadID returns a fresh thread identifier.
func NewThreadID() ThreadID { return id.New() }

// NewWorkspaceID returns a fresh workspace identifier.
func NewWorkspaceID() WorkspaceID { return id.New() }

// NewSessionID returns a fresh session identifier.
func NewSessionID() SessionID { return id.New() }
