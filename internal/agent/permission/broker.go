package permission

import (
	"context"
	"errors"
	"sync"
	"time"

	"poietica/internal/agent/core"
)

// ErrNoPending is returned when resolving an unknown request.
var ErrNoPending = errors.New("no pending permission request")

// Request is the full, auditable shape of an ask.
type Request struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"session_id"`
	TurnID      string    `json:"turn_id,omitempty"`
	TraceID     string    `json:"trace_id,omitempty"`
	ToolCallID  string    `json:"tool_call_id"`
	ToolName    string    `json:"tool_name"`
	Input       string    `json:"input,omitempty"`
	Mode        string    `json:"mode,omitempty"`
	RuleID      string    `json:"rule_id,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	RiskLevel   string    `json:"risk_level,omitempty"`
	SideEffect  string    `json:"side_effect,omitempty"`
	RequestedAt time.Time `json:"requested_at"`
}

// Resolution is the client's answer.
type Resolution struct {
	Decision      Decision `json:"decision"`
	Reason        string   `json:"reason,omitempty"`
	ModifiedInput string   `json:"modified_input,omitempty"`
	Remember      bool     `json:"remember,omitempty"`
	Scope         string   `json:"scope,omitempty"`
}

// BrokerPort is the async client boundary. The desktop app, tests, and
// headless hosts all implement this; the runtime never knows which.
type BrokerPort interface {
	Request(ctx context.Context, req Request) (Resolution, error)
	Pending() []Request
}

// Broker is the default in-process broker. A client resolves requests by id;
// an aborted context removes the pending entry so it cannot leak.
type Broker struct {
	mu       sync.Mutex
	pending  map[string]chan Resolution
	requests map[string]Request
}

// NewBroker returns an empty broker.
func NewBroker() *Broker {
	return &Broker{pending: map[string]chan Resolution{}, requests: map[string]Request{}}
}

// Request publishes a request and waits for a resolution or cancellation.
func (b *Broker) Request(ctx context.Context, req Request) (Resolution, error) {
	if req.ID == "" {
		req.ID = core.NewID("permreq")
	}
	if req.RequestedAt.IsZero() {
		req.RequestedAt = time.Now()
	}
	ch := make(chan Resolution, 1)
	b.mu.Lock()
	b.pending[req.ID] = ch
	b.requests[req.ID] = req
	b.mu.Unlock()

	select {
	case res := <-ch:
		b.remove(req.ID)
		return res, nil
	case <-ctx.Done():
		b.remove(req.ID)
		return Resolution{Decision: Deny, Reason: "permission request was cancelled"}, ctx.Err()
	}
}

// Resolve answers a pending request.
func (b *Broker) Resolve(id string, res Resolution) error {
	b.mu.Lock()
	ch := b.pending[id]
	b.mu.Unlock()
	if ch == nil {
		return ErrNoPending
	}
	select {
	case ch <- res:
	default:
	}
	return nil
}

// Pending returns the open requests in arrival order.
func (b *Broker) Pending() []Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Request, 0, len(b.requests))
	for _, req := range b.requests {
		out = append(out, req)
	}
	return out
}

// Cancel removes a pending request without answering it.
func (b *Broker) Cancel(id string) { b.remove(id) }

func (b *Broker) remove(id string) {
	b.mu.Lock()
	delete(b.pending, id)
	delete(b.requests, id)
	b.mu.Unlock()
}

// DenyAll is the fail-closed broker for headless or background runs. It never
// blocks, so a missing UI can never hang a turn.
type DenyAll struct{}

// Request implements BrokerPort.
func (DenyAll) Request(context.Context, Request) (Resolution, error) {
	return Resolution{Decision: Deny, Reason: "no interactive permission client is attached"}, nil
}

// Pending implements BrokerPort.
func (DenyAll) Pending() []Request { return nil }

// FuncBroker adapts a function to BrokerPort, for the desktop app and tests.
type FuncBroker struct {
	RequestFn func(context.Context, Request) (Resolution, error)
	PendingFn func() []Request
}

// Request implements BrokerPort.
func (b FuncBroker) Request(ctx context.Context, req Request) (Resolution, error) {
	if b.RequestFn == nil {
		return DenyAll{}.Request(ctx, req)
	}
	return b.RequestFn(ctx, req)
}

// Pending implements BrokerPort.
func (b FuncBroker) Pending() []Request {
	if b.PendingFn == nil {
		return nil
	}
	return b.PendingFn()
}
