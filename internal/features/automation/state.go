package automation

import "veylo/internal/features/automation/view"

// State is the automations page's view state. The UI thread owns it: loading
// fills a new value off the UI thread and posts the assignment, so a render
// never races the database.
type State struct {
	View    view.Model
	Loaded  bool
	Loading bool
}
