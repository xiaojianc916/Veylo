// owner: features/conversation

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

// ThreadCreated is published after the thread row exists and its root session
// is open. Subscribers that need details query ThreadStarter's owner.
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

// TurnFinished reports the end of a turn, with the usage it consumed. Turn is
// the agent's turn identity; usage keys on (Thread, Turn) so replayed events
// never double-count.
type TurnFinished struct {
	Thread ThreadID
	Turn   string
	Status TurnStatus
	Usage  TokenUsage
	Model  string
	At     time.Time
}

// StartSpec is what another feature asks for when it starts a thread. Model and
// mode are zero when the user's defaults should apply.
type StartSpec struct {
	Workspace WorkspaceID
	Origin    Origin
	Title     string
	// Prompt is an optional first user message. Empty starts an idle thread.
	Prompt string
	Model  ModelRef
	Mode   Mode
	// Headless marks sessions that nobody is watching: automation and tests.
	Headless bool
}

// ThreadStarter creates threads for other features; features/conversation
// implements it.
type ThreadStarter interface {
	StartThread(ctx context.Context, spec StartSpec) (ThreadID, error)
}

// ThreadReader is the read side other features use, so they never query the
// conversation tables directly.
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

// ThreadModelSetter switches a thread's model at the next turn boundary.
type ThreadModelSetter interface {
	SetThreadModel(ctx context.Context, t ThreadID, m ModelRef) error
}

type ThreadModeSetter interface {
	SetThreadMode(ctx context.Context, t ThreadID, mode Mode) error
}

// Mode is the permission posture of a thread.
type Mode string

const (
	ModePlan     Mode = "plan"
	ModeAsk      Mode = "ask"
	ModeAutoEdit Mode = "autoedit"
	ModeAuto     Mode = "auto"
)

// Rank orders modes from strictest to least strict. Workspace files may only
// move a setting toward a lower rank.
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
