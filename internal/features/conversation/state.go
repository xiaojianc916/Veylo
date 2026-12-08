package conversation

import (
	"veylo/internal/contract"
	convview "veylo/internal/features/conversation/view"
)

// State is the conversation surface's view state: the open thread's view
// model, the sidebar's thread projection and the composer's page-local
// fields. Only the UI thread mutates it; the session's subscription and the
// loaders post assignments through the dispatcher.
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
