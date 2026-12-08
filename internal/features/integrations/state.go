package integrations

import "veylo/internal/features/integrations/view"

// State is the management pages' view state. The UI thread owns it; the
// refresh helpers fill sections off the UI thread and set the view's signals
// on the UI thread. Loaded and Loading are keyed by section ("plugins", "mcp",
// ...).
type State struct {
	View    view.Model
	Loaded  map[string]bool
	Loading map[string]bool
}

// NewState returns the management state with the view's signals made.
func NewState() State {
	return State{
		View:    *view.NewModel(),
		Loaded:  map[string]bool{},
		Loading: map[string]bool{},
	}
}
