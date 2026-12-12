package core

import "veylo/internal/kit/id"

type SessionID string

type TurnID string

func NewSessionID() SessionID { return SessionID(id.New()) }

func NewTurnID() TurnID { return TurnID(id.New()) }

func NewID(prefix string) string { return prefix + "_" + string(id.New()) }
