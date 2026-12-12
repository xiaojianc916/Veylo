package integrations

import "veylo/internal/features/integrations/view"

type State struct {
	View    view.Model
	Loaded  map[string]bool
	Loading map[string]bool
}

func NewState() State {
	return State{
		View:    *view.NewModel(),
		Loaded:  map[string]bool{},
		Loading: map[string]bool{},
	}
}
