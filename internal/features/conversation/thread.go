package conversation

import (
	"time"

	"veylo/internal/contract"
	"veylo/internal/kit/errs"
)

// Thread is one conversation's metadata. The content lives in the event log.
type Thread struct {
	ID        contract.ThreadID
	Title     string
	Workspace contract.WorkspaceID
	Pinned    bool
	Archived  bool
	Folder    string
	Unread    bool
	// Mode is the permission posture used for turns.
	Mode string
	// Headless means approvals are answered by the headless policy.
	Headless bool
	// RunState is idle, running or interrupted.
	RunState string
	// LastOpenedAt is when the user last opened the thread; zero means never.
	LastOpenedAt time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Validate checks the invariants a thread must hold.
func (t Thread) Validate() error {
	if t.ID == "" {
		return errs.Newf(errs.ErrInvalid, "thread has no ID")
	}
	if t.Title == "" {
		return errs.Newf(errs.ErrInvalid, "thread has no title")
	}
	switch t.RunState {
	case "", "idle", "running", "interrupted":
	default:
		return errs.Newf(errs.ErrInvalid, "unknown run state %q", t.RunState)
	}
	return nil
}
