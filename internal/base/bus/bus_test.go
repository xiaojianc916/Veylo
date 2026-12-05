package bus_test

import (
	"testing"
	"time"

	"poietica/internal/base/bus"
)

type renameEvent struct {
	Thread string
	Title  string
}

type usageEvent struct {
	Thread  string
	Percent float64
}

func TestEventsArriveInOrder(t *testing.T) {
	b := bus.New()
	defer b.Close()
	sub := bus.Subscribe[renameEvent](b, bus.Policy[renameEvent]{Buffer: 8})
	defer sub.Close()

	bus.Publish(b, renameEvent{Thread: "a", Title: "one"})
	bus.Publish(b, renameEvent{Thread: "a", Title: "two"})

	for _, want := range []string{"one", "two"} {
		select {
		case got := <-sub.Events():
			if got.Title != want {
				t.Fatalf("title = %q, want %q", got.Title, want)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for event")
		}
	}
}

func TestPublishWithoutSubscribersIsNoop(t *testing.T) {
	b := bus.New()
	defer b.Close()
	bus.Publish(b, usageEvent{Thread: "a", Percent: 1})
}

func TestDropOldestReportsLagged(t *testing.T) {
	b := bus.New()
	defer b.Close()
	sub := bus.Subscribe[usageEvent](b, bus.Policy[usageEvent]{Buffer: 2})
	defer sub.Close()

	for i := 0; i < 5; i++ {
		bus.Publish(b, usageEvent{Thread: "t", Percent: float64(i)})
	}
	select {
	case lag := <-sub.Lagged():
		if lag.Dropped < 1 {
			t.Fatalf("Lagged.Dropped = %d", lag.Dropped)
		}
		if lag.Topic == "" {
			t.Fatal("Lagged.Topic is empty")
		}
	case <-time.After(time.Second):
		t.Fatal("no Lagged notice")
	}
}

func TestCoalesceKeepsLatestPerKey(t *testing.T) {
	b := bus.New()
	defer b.Close()
	sub := bus.Subscribe[usageEvent](b, bus.Policy[usageEvent]{
		Buffer:   2,
		Overflow: bus.Coalesce,
		Key:      func(e usageEvent) any { return e.Thread },
	})
	defer sub.Close()

	for i := 1; i <= 5; i++ {
		bus.Publish(b, usageEvent{Thread: "a", Percent: float64(i)})
	}

	// Delivery runs concurrently with publishing, so the first event read may
	// be an early value. What coalescing guarantees is that the last value
	// read is the newest, and that nothing was dropped.
	var last usageEvent
	for i := 0; i < 2; i++ {
		select {
		case ev := <-sub.Events():
			last = ev
		case <-time.After(time.Second):
			t.Fatal("timed out")
		}
	}
	if last.Percent != 5 {
		t.Fatalf("last event = %+v, want the newest value (5)", last)
	}
	select {
	case lag := <-sub.Lagged():
		t.Fatalf("unexpected Lagged: %+v", lag)
	default:
	}
}

func TestCloseClosesEvents(t *testing.T) {
	b := bus.New()
	sub := bus.Subscribe[renameEvent](b, bus.Policy[renameEvent]{})
	sub.Close()
	select {
	case _, ok := <-sub.Events():
		if ok {
			t.Fatal("Events yielded a value after Close")
		}
	case <-time.After(time.Second):
		t.Fatal("Events was not closed")
	}
	sub.Close() // idempotent
}

func TestSubscribeAfterBusCloseIsDead(t *testing.T) {
	b := bus.New()
	b.Close()
	sub := bus.Subscribe[renameEvent](b, bus.Policy[renameEvent]{})
	select {
	case _, ok := <-sub.Events():
		if ok {
			t.Fatal("dead subscription delivered")
		}
	default:
		t.Fatal("dead subscription's channel is still open")
	}
	bus.Publish(b, renameEvent{Thread: "x"})
	sub.Close()
}
