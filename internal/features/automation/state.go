package automation

import "veylo/internal/features/automation/view"

// State is the automations page's view state. The UI thread owns it: loading
// reads the database off the UI thread and sets the view's signals on the UI
// thread, so a render never races the database.
type State struct {
	View    view.Model
	Loaded  bool
	Loading bool
}

// NewState returns the page state with the view's signals made.
func NewState() State { return State{View: *view.NewModel()} }
