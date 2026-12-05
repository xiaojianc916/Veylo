package dispatch_test

import (
	"sync/atomic"
	"testing"
	"time"

	"poietica/internal/workbench/dispatch"
)

func TestPostCoalescesIntoOneFrame(t *testing.T) {
	var invalidations atomic.Int32
	var runs atomic.Int32
	var pending []func()
	d := dispatch.New(dispatch.Options{
		Main:       func(fn func()) { pending = append(pending, fn) },
		Invalidate: func() { invalidations.Add(1) },
		Frame:      time.Millisecond,
	})
	d.Post(func() { runs.Add(1) })
	d.Post(func() { runs.Add(1) })
	d.Post(func() { runs.Add(1) })
	if len(pending) != 1 {
		t.Fatalf("scheduled %d drains, want 1", len(pending))
	}
	pending[0]()
	d.Stop()
	if got := runs.Load(); got != 3 {
		t.Fatalf("ran %d functions, want 3", got)
	}
	if got := invalidations.Load(); got != 1 {
		t.Fatalf("invalidated %d times, want 1", got)
	}
}

func TestPostKeyedKeepsLatest(t *testing.T) {
	var invalidations atomic.Int32
	values := make([]string, 0, 4)
	var pending []func()
	d := dispatch.New(dispatch.Options{
		Main:       func(fn func()) { pending = append(pending, fn) },
		Invalidate: func() { invalidations.Add(1) },
		Frame:      time.Millisecond,
	})
	d.PostKeyed("progress", func() { values = append(values, "old") })
	d.PostKeyed("progress", func() { values = append(values, "new") })
	if len(pending) != 1 {
		t.Fatalf("scheduled %d drains", len(pending))
	}
	pending[0]()
	d.Stop()
	if len(values) != 1 || values[0] != "new" {
		t.Fatalf("values = %v, want only the latest", values)
	}
	if got := invalidations.Load(); got != 1 {
		t.Fatalf("invalidated %d times", got)
	}
}

func TestPanicInOneFunctionDoesNotBlockOthers(t *testing.T) {
	var ran atomic.Int32
	d := dispatch.New(dispatch.Options{Frame: time.Millisecond})
	d.Post(func() { panic("boom") })
	d.Post(func() { ran.Add(1) })
	time.Sleep(20 * time.Millisecond)
	d.Stop()
	if ran.Load() != 1 {
		t.Fatal("second function did not run after a panic")
	}
}

func TestStopDropsPendingWork(t *testing.T) {
	var ran atomic.Int32
	d := dispatch.New(dispatch.Options{Frame: 50 * time.Millisecond})
	d.Stop()
	d.Post(func() { ran.Add(1) })
	time.Sleep(20 * time.Millisecond)
	if ran.Load() != 0 {
		t.Fatal("post after Stop ran")
	}
}
