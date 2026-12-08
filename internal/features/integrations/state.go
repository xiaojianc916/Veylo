package integrations

import "veylo/internal/features/integrations/view"

// State is the management pages' view state. The UI thread owns it; the
// refresh helpers fill sections off the UI thread and post the assignments.
// Loaded and Loading are keyed by section ("plugins", "mcp", ...).
type State struct {
	View    view.Model
	Loaded  map[string]bool
	Loading map[string]bool
}
