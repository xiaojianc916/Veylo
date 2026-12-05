// owner: features/usage

package contract

import (
	"context"
	"time"
)

// UsageRecorded is one finished request's usage, published after the event
// log recorded it.
type UsageRecorded struct {
	Thread ThreadID
	Model  ModelRef
	Usage  TokenUsage
	At     time.Time
}

// UsageSummary is a thread's usage so far.
type UsageSummary struct {
	Thread  ThreadID
	Usage   TokenUsage
	Turns   int
	Updated time.Time
}

// UsageReader serves the usage page and the status bar.
type UsageReader interface {
	Summary(ctx context.Context) ([]UsageSummary, error)
	ForThread(ctx context.Context, t ThreadID) (UsageSummary, error)
	// Today returns the totals since local midnight.
	Today(ctx context.Context) (TokenUsage, error)
}
