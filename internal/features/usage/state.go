package usage

import "veylo/internal/features/usage/view"

// State is the usage page's view state. The UI thread owns it; the loader
// builds the page data off the UI thread and sets the view's signal on the UI
// thread.
type State struct {
	View    view.Page
	Loaded  bool
	Loading bool
}

// NewState returns the page state with the view's data signal made.
func NewState() State { return State{View: *view.NewPage(view.PageData{})} }
