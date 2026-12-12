package contract

import (
	"context"
	"time"
)

type WorkspaceInfo struct {
	ID      WorkspaceID
	Root    string
	Name    string
	Trusted bool
	IsGit   bool
	Branch  string
}

type WorkspaceOpened struct {
	Workspace WorkspaceInfo
	At        time.Time
}

type WorkspaceClosed struct {
	Workspace WorkspaceID
	At        time.Time
}

type WorkspaceTrustChanged struct {
	Workspace WorkspaceID
	Trusted   bool
	At        time.Time
}

type WorkspaceReader interface {
	Workspace(ctx context.Context, id WorkspaceID) (WorkspaceInfo, error)
	ActiveWorkspace(ctx context.Context) (WorkspaceInfo, bool)
}

type PathGuard interface {
	Inside(ctx context.Context, ws WorkspaceID, path string) (bool, error)
}
