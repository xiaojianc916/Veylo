// owner: features/workspace

package contract

import (
	"context"
	"time"
)

// WorkspaceInfo is the description other features see.
type WorkspaceInfo struct {
	ID   WorkspaceID
	Root string
	Name string
	// Trusted reports whether the user trusted this folder. Untrusted folders
	// contribute only tightening configuration.
	Trusted bool
	IsGit   bool
	Branch  string
}

// WorkspaceOpened is published after a workspace is registered and the user
// can use it.
type WorkspaceOpened struct {
	Workspace WorkspaceInfo
	At        time.Time
}

// WorkspaceClosed is published when a workspace tab goes away.
type WorkspaceClosed struct {
	Workspace WorkspaceID
	At        time.Time
}

// WorkspaceTrustChanged is published after the user grants or revokes trust.
type WorkspaceTrustChanged struct {
	Workspace WorkspaceID
	Trusted   bool
	At        time.Time
}

// WorkspaceReader is how other features ask about workspaces.
type WorkspaceReader interface {
	Workspace(ctx context.Context, id WorkspaceID) (WorkspaceInfo, error)
	ActiveWorkspace(ctx context.Context) (WorkspaceInfo, bool)
}

// PathGuard answers whether a path is inside a workspace or an authorized
// directory. The policy layer uses it for the hard boundary check.
type PathGuard interface {
	// Inside reports whether path resolves, after following symlinks, inside
	// the workspace or one of the user's authorized roots.
	Inside(ctx context.Context, ws WorkspaceID, path string) (bool, error)
}
