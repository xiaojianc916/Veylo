package workspace

import "veylo/internal/features/workspace/view"

type State struct {
	View      view.Model
	Workspace Workspace
	Loaded    bool
	Loading   bool
}

func NewState() State { return State{View: *view.NewModel()} }
