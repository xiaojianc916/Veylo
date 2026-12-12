package conversation

import (
	"time"

	"veylo/internal/contract"
	"veylo/internal/kit/errs"
)

type Thread struct {
	ID           contract.ThreadID
	Title        string
	Workspace    contract.WorkspaceID
	Pinned       bool
	Archived     bool
	Folder       string
	Unread       bool
	Mode         string
	Headless     bool
	RunState     string
	LastOpenedAt time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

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
