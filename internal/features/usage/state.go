package usage

import "veylo/internal/features/usage/view"

// State is the usage page's view state. The UI thread owns it; the loader
// builds the page data off the UI thread and posts the assignment.
type State struct {
	Data    view.PageData
	Loaded  bool
	Loading bool
}
