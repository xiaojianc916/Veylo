package usage

import "veylo/internal/features/usage/view"

type State struct {
	View    view.Page
	Loaded  bool
	Loading bool
}

func NewState() State { return State{View: *view.NewPage(view.PageData{})} }
