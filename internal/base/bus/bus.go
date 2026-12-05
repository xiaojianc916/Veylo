// Package bus is the in-process notification bus for facts that modules want
// to announce: "a thread was renamed", "usage changed".
//
// It is not a transport for session content (that is the session subscription
// in agent/session) and it never carries state that matters: a subscriber that
// falls behind gets a Lagged notice and is expected to re-read the source of
// truth. Publishing never blocks, and one slow subscriber cannot slow another.
package bus

import (
	"reflect"
	"sync"
)

// Overflow says what a full subscriber queue does with a new event.
type Overflow uint8

const (
	// DropOldest discards the oldest queued event and counts it. The
	// subscriber later receives one Lagged notice telling it how many it
	// missed, so it can reload.
	DropOldest Overflow = iota
	// Coalesce replaces a queued event with the same Key. Use it for
	// "latest value" topics such as progress or per-thread usage.
	Coalesce
)

// Policy configures one subscription.
type Policy[T any] struct {
	// Buffer is the queue length. Zero means 64.
	Buffer int
	// Overflow selects the behaviour when the queue is full.
	Overflow Overflow
	// Key identifies events that supersede each other under Coalesce.
	// Nil makes Coalesce behave like DropOldest. Keys must be comparable.
	Key func(T) any
}

// Lagged tells a subscriber that it missed events on Topic. It should re-query
// the source of truth rather than try to infer the missed state.
type Lagged struct {
	Topic   string
	Dropped int
}

// Bus routes typed events to subscribers. The zero value is not usable; call
// New.
type Bus struct {
	mu     sync.Mutex
	topics map[reflect.Type]*topic
	closed bool
}

// New returns an empty bus.
func New() *Bus { return &Bus{topics: map[reflect.Type]*topic{}} }

// topic is the type-erased delivery list for one event type.
type topic struct {
	name string
	mu   sync.Mutex
	subs []subscriber
}

// subscriber receives events as `any` and narrows them itself, which keeps the
// bus free of per-type generics in its maps.
type subscriber interface {
	enqueue(any)
	shutdown()
}

// Publish sends ev to every subscriber of its type. It never blocks: a slow
// subscriber only fills its own queue, and overflow is handled by its policy.
func Publish[T any](b *Bus, ev T) {
	t := b.topicFor(reflect.TypeOf((*T)(nil)).Elem(), false)
	if t == nil {
		return
	}
	t.publish(ev)
}

// Subscribe adds a subscriber for T. The caller owns the returned Sub and must
// Close it.
func Subscribe[T any](b *Bus, p Policy[T]) *Sub[T] {
	typ := reflect.TypeOf((*T)(nil)).Elem()
	t := b.topicFor(typ, true)
	s := newSubImpl(t, typ.String(), p)
	if t == nil {
		// The bus is closed (or never created a topic): hand back a
		// subscription that is already shut, so callers need no special case.
		s.shutdown()
		return &Sub[T]{impl: s}
	}
	s.loopG.Add(1)
	go s.deliver()
	t.add(s)
	return &Sub[T]{impl: s}
}

func (b *Bus) topicFor(typ reflect.Type, create bool) *topic {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil
	}
	if t, ok := b.topics[typ]; ok {
		return t
	}
	if !create {
		return nil
	}
	t := &topic{name: typ.String()}
	b.topics[typ] = t
	return t
}

func (t *topic) publish(v any) {
	t.mu.Lock()
	subs := append([]subscriber(nil), t.subs...)
	t.mu.Unlock()
	for _, s := range subs {
		s.enqueue(v)
	}
}

func (t *topic) add(s subscriber) {
	t.mu.Lock()
	t.subs = append(t.subs, s)
	t.mu.Unlock()
}

func (t *topic) remove(s subscriber) {
	t.mu.Lock()
	for i, x := range t.subs {
		if x == s {
			t.subs = append(t.subs[:i], t.subs[i+1:]...)
			break
		}
	}
	t.mu.Unlock()
}

func (t *topic) close() {
	t.mu.Lock()
	subs := append([]subscriber(nil), t.subs...)
	t.subs = nil
	t.mu.Unlock()
	for _, s := range subs {
		s.shutdown()
	}
}

// subImpl is the per-type subscription state.
type subImpl[T any] struct {
	topic  *topic
	name   string
	policy Policy[T]

	mu       sync.Mutex
	queue    []T
	keyIndex map[any]int
	dropped  int

	notify chan struct{}
	events chan T
	lagged chan Lagged
	done   chan struct{}

	closeOnce  sync.Once
	eventsOnce sync.Once
	loopG      sync.WaitGroup
}

func newSubImpl[T any](t *topic, name string, p Policy[T]) *subImpl[T] {
	return &subImpl[T]{
		topic:  t,
		name:   name,
		policy: p,
		notify: make(chan struct{}, 1),
		events: make(chan T),
		lagged: make(chan Lagged, 1),
		done:   make(chan struct{}),
	}
}

func (s *subImpl[T]) enqueue(v any) {
	ev, ok := v.(T)
	if !ok {
		return
	}
	s.mu.Lock()
	if s.closedLocked() {
		s.mu.Unlock()
		return
	}
	buffer := s.policy.Buffer
	if buffer <= 0 {
		buffer = 64
	}
	usesKeys := s.policy.Overflow == Coalesce && s.policy.Key != nil
	if usesKeys && s.keyIndex == nil {
		s.keyIndex = map[any]int{}
	}
	if len(s.queue) >= buffer {
		if usesKeys {
			if i, ok := s.keyIndex[safeKey(s.policy.Key(ev))]; ok {
				s.queue[i] = ev
				s.mu.Unlock()
				s.signal()
				return
			}
		}
		s.dropOldestLocked()
		s.dropped++
		// Tell the subscriber now rather than when the queue drains: it may be
		// blocked reading, and it needs to know to reload.
		select {
		case s.lagged <- Lagged{Topic: s.name, Dropped: s.dropped}:
			s.dropped = 0
		default:
		}
	}
	if usesKeys {
		s.keyIndex[safeKey(s.policy.Key(ev))] = len(s.queue)
	}
	s.queue = append(s.queue, ev)
	s.mu.Unlock()
	s.signal()
}

// dropOldestLocked removes queue[0] and reindexes coalesce keys.
func (s *subImpl[T]) dropOldestLocked() {
	if len(s.queue) == 0 {
		return
	}
	if s.policy.Overflow == Coalesce && s.policy.Key != nil {
		delete(s.keyIndex, safeKey(s.policy.Key(s.queue[0])))
		for k, i := range s.keyIndex {
			s.keyIndex[k] = i - 1
		}
	}
	s.queue = s.queue[1:]
}

// safeKey makes a nil key usable in a map without colliding with real keys.
func safeKey(k any) any {
	if k == nil {
		return nilKey{}
	}
	return k
}

type nilKey struct{}

func (s *subImpl[T]) signal() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *subImpl[T]) closedLocked() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// deliver moves queued events to events. Blocking here delays only this
// subscription; the publisher has already moved on.
func (s *subImpl[T]) deliver() {
	defer s.loopG.Done()
	defer s.closeEvents()
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.mu.Unlock()
			select {
			case <-s.notify:
				continue
			case <-s.done:
				return
			}
		}
		ev := s.queue[0]
		s.dropOldestLocked()
		s.mu.Unlock()
		select {
		case s.events <- ev:
		case <-s.done:
			return
		}
	}
}

func (s *subImpl[T]) shutdown() {
	s.closeOnce.Do(func() {
		if s.topic != nil {
			s.topic.remove(s)
		}
		close(s.done)
	})
	s.loopG.Wait()
	s.closeEvents()
}

func (s *subImpl[T]) closeEvents() {
	s.eventsOnce.Do(func() { close(s.events) })
}

// Sub is one subscription. Events arrive on Events in publish order, minus
// whatever the overflow policy dropped; Lagged reports drops.
type Sub[T any] struct{ impl *subImpl[T] }

// Events is the delivery channel. It closes when Close is called.
func (s *Sub[T]) Events() <-chan T { return s.impl.events }

// Lagged reports dropped events. The channel is never closed; a subscriber
// that does not read it simply misses the notices, which is harmless because
// they only advise a reload.
func (s *Sub[T]) Lagged() <-chan Lagged { return s.impl.lagged }

// Close unsubscribes and stops delivery. It is safe to call more than once.
func (s *Sub[T]) Close() { s.impl.shutdown() }

// Close shuts the bus down and closes every subscription. Publishing after
// Close is a no-op.
func (b *Bus) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	topics := make([]*topic, 0, len(b.topics))
	for _, t := range b.topics {
		topics = append(topics, t)
	}
	b.topics = map[reflect.Type]*topic{}
	b.mu.Unlock()
	for _, t := range topics {
		t.close()
	}
}

// TopicName returns a diagnostic name for T, for logs and tests.
func TopicName[T any]() string {
	return reflect.TypeOf((*T)(nil)).Elem().String()
}
