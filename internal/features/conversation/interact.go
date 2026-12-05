package conversation

import (
	"context"

	"poietica/internal/agent/core"
)

// Broker asks the UI for an answer. The shell implements it by posting a card
// and waiting; automation leaves it nil and gets the headless policy.
type Broker interface {
	Request(ctx context.Context, in core.Interaction) (core.Response, error)
}

// Interactor implements core.Interactor for a thread. Approvals bubble from
// sub-sessions to the root thread here: the broker shows one card per request,
// which always carries the session that asked.
type Interactor struct{ Broker Broker }

// NewInteractor returns the interactor.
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
