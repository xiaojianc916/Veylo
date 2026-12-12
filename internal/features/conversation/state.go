package conversation

import (
	"veylo/internal/contract"
	convview "veylo/internal/features/conversation/view"
)

type State struct {
	View      convview.Model
	Threads   []Thread
	Draft     string
	Err       string
	Notice    string
	Opening   bool
	Pending   contract.ThreadID
	Thread    string
	Workspace string
}
