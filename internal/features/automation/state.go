package automation

import "veylo/internal/features/automation/view"

type State struct {
	View    view.Model
	Loaded  bool
	Loading bool
}

func NewState() State { return State{View: *view.NewModel()} }
