// A lagging subscriber gets a Lagged notice and must re-read the source of
// truth. Publishing never blocks, so one slow subscriber cannot slow another.
package bus

import (
	"reflect"
	"sync"
)

type Overflow uint8

const (
	DropOldest Overflow = iota
	Coalesce
)

type Policy[T any] struct {
	Buffer   int
	Overflow Overflow
	Key      func(T) any
}

type Lagged struct {
	Topic   string
	Dropped int
}

type Bus struct {
	mu     sync.Mutex
	topics map[reflect.Type]*topic
	closed bool
}

func New() *Bus { return &Bus{topics: map[reflect.Type]*topic{}} }

type topic struct {
	name string
	mu   sync.Mutex
	subs []subscriber
}

type subscriber interface {
	enqueue(any)
	shutdown()
}

func Publish[T any](b *Bus, ev T) {
	t := b.topicFor(reflect.TypeOf((*T)(nil)).Elem(), false)
	if t == nil {
		return
	}
	t.publish(ev)
}

func Subscribe[T any](b *Bus, p Policy[T]) *Sub[T] {
	typ := reflect.TypeOf((*T)(nil)).Elem()
	t := b.topicFor(typ, true)
	s := newSubImpl(t, typ.String(), p)
	if t == nil {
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

type Sub[T any] struct{ impl *subImpl[T] }

func (s *Sub[T]) Events() <-chan T { return s.impl.events }

func (s *Sub[T]) Lagged() <-chan Lagged { return s.impl.lagged }

func (s *Sub[T]) Close() { s.impl.shutdown() }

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

func TopicName[T any]() string {
	return reflect.TypeOf((*T)(nil)).Elem().String()
}
