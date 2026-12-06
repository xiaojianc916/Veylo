// owner: features/workspace

package contract

import (
	"context"
	"time"
)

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

// WorkspaceOpened is published after a workspace is registered and usable.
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

// PathGuard answers whether a path is inside a workspace or an authorized
// directory; the policy layer uses it for the hard boundary check.
type PathGuard interface {
	// Inside reports whether path resolves, after following symlinks, inside
	// the workspace or one of the user's authorized roots.
	Inside(ctx context.Context, ws WorkspaceID, path string) (bool, error)
}
