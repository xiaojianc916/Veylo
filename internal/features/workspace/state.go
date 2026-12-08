package workspace

import "veylo/internal/features/workspace/view"

// State is the workspace surface's view state: the file tree, preview, review
// and terminal panes. The UI thread owns it; the loaders read the filesystem
// and git off the UI thread and post the assignments.
type State struct {
	View         view.Model
	Workspace    Workspace
	PreviewText  string
	TerminalText string
	Command      string
	Running      bool
	Loaded       bool
	Loading      bool
}
