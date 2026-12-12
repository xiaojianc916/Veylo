package conversation

import (
	"context"

	"veylo/internal/agent/core"
)

type Broker interface {
	Request(ctx context.Context, in core.Interaction) (core.Response, error)
}

type Interactor struct{ Broker Broker }

func NewInteractor(b Broker) Interactor { return Interactor{Broker: b} }

// Request implements core.Interactor. Without a broker every request is
// denied, which is the documented headless behaviour: automation never blocks
// on a person.
func (i Interactor) Request(ctx context.Context, in core.Interaction) (core.Response, error) {
	if i.Broker == nil {
		return core.Response{Answered: false}, nil
	}
	return i.Broker.Request(ctx, in)
}
