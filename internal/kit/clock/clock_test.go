package clock_test

import (
	"context"
	"testing"
	"time"

	"poietica/internal/kit/clock"
)

func TestFakeFiresInOrder(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := clock.NewFake(start)
	first := c.NewTimer(10 * time.Millisecond)
	second := c.NewTimer(20 * time.Millisecond)

	c.Advance(10 * time.Millisecond)
	select {
	case <-first.C():
	default:
		t.Fatal("first timer did not fire")
	}
	select {
	case <-second.C():
		t.Fatal("second timer fired early")
	default:
	}

	c.Advance(10 * time.Millisecond)
	select {
	case <-second.C():
	default:
		t.Fatal("second timer did not fire")
	}
	if got := c.Now(); !got.Equal(start.Add(20 * time.Millisecond)) {
		t.Fatalf("Now = %v", got)
	}
}

func TestFakeStop(t *testing.T) {
	c := clock.NewFake(time.Unix(0, 0))
	tm := c.NewTimer(time.Second)
	if !tm.Stop() {
		t.Fatal("Stop reported false for an armed timer")
	}
	c.Advance(time.Second)
	select {
	case <-tm.C():
		t.Fatal("stopped timer fired")
	default:
	}
}

func TestSleepStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if clock.Sleep(ctx, clock.Real{}, time.Hour) {
		t.Fatal("Sleep reported the full wait after cancellation")
	}
}

func TestSleepCompletes(t *testing.T) {
	if !clock.Sleep(context.Background(), clock.Real{}, time.Millisecond) {
		t.Fatal("Sleep did not complete")
	}
}
