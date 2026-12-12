// Package core holds the provider- and UI-neutral primitives of the agent
// runtime: branded ids, the append-only session event vocabulary, the event
// reducer, the turn state machine, and the tool scheduler. Nothing here
// imports a provider, a store, or the desktop app; everything above depends
// on it, never the other way around.
package core

import "veylo/internal/kit/id"

// SessionID identifies one conversation; Veylo surfaces it as a thread id.
type SessionID string

// TurnID identifies one user-visible request/response cycle.
type TurnID string

func NewSessionID() SessionID { return SessionID(id.New()) }

func NewTurnID() TurnID { return TurnID(id.New()) }

// NewID returns a prefixed id for auxiliary records (checkpoints, rules,
// background tasks) that are not one of the branded runtime ids.
func NewID(prefix string) string { return prefix + "_" + string(id.New()) }
