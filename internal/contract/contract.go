package contract

import (
	"veylo/internal/kit/id"
)

type ThreadID = id.ID

type WorkspaceID = id.ID

type SessionID = id.ID

type InteractionID = id.ID

func NewThreadID() ThreadID { return id.New() }

func NewWorkspaceID() WorkspaceID { return id.New() }

func NewSessionID() SessionID { return id.New() }
