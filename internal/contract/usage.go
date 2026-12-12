package contract

import (
	"context"
	"time"
)

type UsageRecorded struct {
	Thread ThreadID
	Model  ModelRef
	Usage  TokenUsage
	At     time.Time
}

type UsageSummary struct {
	Thread  ThreadID
	Usage   TokenUsage
	Turns   int
	Updated time.Time
}

type UsageReader interface {
	Summary(ctx context.Context) ([]UsageSummary, error)
	ForThread(ctx context.Context, t ThreadID) (UsageSummary, error)
	Today(ctx context.Context) (TokenUsage, error)
}
