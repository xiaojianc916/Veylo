package session

import (
	"context"

	"poietica/internal/agent/core"
	"poietica/internal/kit/errs"
)

// SubOptions configures a subscription.
type SubOptions struct {
	// From is the cursor: events with Seq > From are delivered. Zero replays
	// the whole log.
	From uint64
	// LatestOnly skips event replay entirely; Next returns the current
	// projection and live state once, for indicators that only need "now".
	LatestOnly bool
}

// Batch is one delivery: persistent events in order, and the latest merged
// streaming state when it changed.
type Batch struct {
	Events []core.SessionEvent
	Live   *LiveState
}

// Subscription is a cursor over the log plus a view of live state. Slow
// subscribers lag; they never lose persistent events because the cursor reads
// the log, not a queue.
type Subscription struct {
	actor      *Actor
	cursor     uint64
	latestOnly bool
	lastLive   uint64
	closed     bool
	notify     chan struct{}
}

// Subscribe opens a subscription.
func (a *Actor) Subscribe(opts SubOptions) *Subscription {
	sub := &Subscription{
		actor: a, cursor: opts.From, latestOnly: opts.LatestOnly,
		notify: make(chan struct{}, 1),
	}
	if opts.LatestOnly {
		sub.cursor = 0
		if head, err := a.deps.Log.Head(context.Background(), a.id); err == nil {
			sub.cursor = head
		}
	}
	a.mu.Lock()
	if a.subs == nil {
		a.subs = map[*Subscription]struct{}{}
	}
	a.subs[sub] = struct{}{}
	a.mu.Unlock()
	return sub
}

// signal wakes this subscription without blocking the actor.
func (s *Subscription) signal() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// Next blocks until there is something to deliver: new persistent events, a
// changed live snapshot, or the context ending. It returns io.EOF after Close.
func (s *Subscription) Next(ctx context.Context) (Batch, error) {
	for {
		if s.closed {
			return Batch{}, errs.ErrClosed
		}
		if s.latestOnly {
			s.latestOnly = false
			return Batch{Live: s.actor.Live()}, nil
		}
		events, live, liveVersion := s.fetch(ctx)
		if len(events) > 0 || live != nil {
			s.cursor = lastSeq(events, s.cursor)
			s.lastLive = liveVersion
			return Batch{Events: events, Live: live}, nil
		}
		select {
		case <-s.notify:
			continue
		case <-ctx.Done():
			return Batch{}, ctx.Err()
		}
	}
}

// fetch reads from the ring when the cursor is inside it, otherwise from the
// log. It returns events, the live state if it changed, and its version.
func (s *Subscription) fetch(ctx context.Context) ([]core.SessionEvent, *LiveState, uint64) {
	s.actor.mu.Lock()
	ring := s.actor.ring
	live := s.actor.live
	liveVersion := uint64(0)
	if live != nil {
		liveVersion = live.Version
	}
	var events []core.SessionEvent
	fromRing := false
	if len(ring) > 0 && ring[0].Seq <= s.cursor+1 {
		fromRing = true
		for _, e := range ring {
			if e.Seq > s.cursor {
				events = append(events, e)
			}
		}
	}
	var result *LiveState
	if live != nil && live.Version != s.lastLive {
		result = live.clone()
	}
	s.actor.mu.Unlock()

	if !fromRing {
		read, err := s.actor.deps.Log.Read(ctx, s.actor.id, s.cursor, 0)
		if err == nil {
			events = read
		}
	}
	return events, result, liveVersion
}

// Close ends the subscription. The actor's log is unaffected.
func (s *Subscription) Close() {
	s.actor.mu.Lock()
	s.closed = true
	delete(s.actor.subs, s)
	s.actor.mu.Unlock()
	s.signal()
}

func lastSeq(events []core.SessionEvent, fallback uint64) uint64 {
	if len(events) == 0 {
		return fallback
	}
	return events[len(events)-1].Seq
}
