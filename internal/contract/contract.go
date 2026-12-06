// Package contract is where modules meet without importing each other: shared
// identifiers, published events, and capability interfaces. It depends only on
// kit and the standard library, so every layer may import it without a cycle.
//
// Each file names the module that owns its types; only that module changes
// them. An interface with a single consumer lives in the consumer's package and
// moves here when a second consumer appears.
package contract

import (
	"veylo/internal/kit/id"
)

type ThreadID = id.ID

type WorkspaceID = id.ID

// SessionID identifies an agent session; a thread has one root session.
type SessionID = id.ID

type InteractionID = id.ID

func NewThreadID() ThreadID { return id.New() }

func NewWorkspaceID() WorkspaceID { return id.New() }

func NewSessionID() SessionID { return id.New() }
