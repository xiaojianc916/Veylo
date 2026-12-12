package contract

import (
	"context"
	"time"
)

type Origin string

const (
	OriginUser       Origin = "user"
	OriginAutomation Origin = "automation"
	OriginFork       Origin = "fork"
	OriginPlugin     Origin = "plugin"
)

type TurnStatus string

const (
	TurnCompleted   TurnStatus = "completed"
	TurnCancelled   TurnStatus = "cancelled"
	TurnFailed      TurnStatus = "failed"
	TurnInterrupted TurnStatus = "interrupted"
)

type ThreadCreated struct {
	Thread    ThreadID
	Workspace WorkspaceID
	Origin    Origin
	At        time.Time
}

type ThreadRenamed struct {
	Thread ThreadID
	Title  string
	At     time.Time
}

type ThreadDeleted struct {
	Thread ThreadID
	At     time.Time
}

type TurnFinished struct {
	Thread ThreadID
	Turn   string
	Status TurnStatus
	Usage  TokenUsage
	Model  string
	At     time.Time
}

type StartSpec struct {
	Workspace WorkspaceID
	Origin    Origin
	Title     string
	Prompt    string
	Model     ModelRef
	Mode      Mode
	Headless  bool
}

type ThreadStarter interface {
	StartThread(ctx context.Context, spec StartSpec) (ThreadID, error)
}

type ThreadReader interface {
	ThreadTitle(ctx context.Context, t ThreadID) (string, error)
	ThreadWorkspace(ctx context.Context, t ThreadID) (WorkspaceID, error)
	RecentThreads(ctx context.Context, limit int) ([]ThreadSummary, error)
}

type ThreadSummary struct {
	Thread    ThreadID
	Title     string
	Workspace WorkspaceID
	UpdatedAt time.Time
	Unread    bool
}

type ThreadModelSetter interface {
	SetThreadModel(ctx context.Context, t ThreadID, m ModelRef) error
}

type ThreadModeSetter interface {
	SetThreadMode(ctx context.Context, t ThreadID, mode Mode) error
}

type Mode string

const (
	ModePlan     Mode = "plan"
	ModeAsk      Mode = "ask"
	ModeAutoEdit Mode = "autoedit"
	ModeAuto     Mode = "auto"
)

func (m Mode) Rank() int {
	switch m {
	case ModePlan:
		return 0
	case ModeAsk:
		return 1
	case ModeAutoEdit:
		return 2
	case ModeAuto:
		return 3
	}
	return 1
}

func (m Mode) Valid() bool {
	switch m {
	case ModePlan, ModeAsk, ModeAutoEdit, ModeAuto:
		return true
	}
	return false
}
