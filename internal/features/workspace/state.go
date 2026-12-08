package workspace

import "veylo/internal/features/workspace/view"

// State is the workspace surface's view state: the file tree, preview, review
// and terminal panes. The UI thread owns it; the loaders read the filesystem
// and git off the UI thread and set the view's signals on the UI thread.
//
// The preview and terminal text, the typed command and the running flag are
// the view's signals, so the surface is the single owner of what it shows.
type State struct {
	View      view.Model
	Workspace Workspace
	Loaded    bool
	Loading   bool
}

// NewState returns the workspace state with the view's signals made.
func NewState() State { return State{View: *view.NewModel()} }
