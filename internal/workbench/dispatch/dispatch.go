// Package dispatch is the single door from background work to the UI thread.
//
// mygo rebuilds the whole view on every update, so a model delta, a database
// notification or a plugin panel update must not call the window directly. The
// dispatcher queues functions, runs them on the main thread, and invalidates
// once per frame however many updates arrived.
package dispatch

import (
	"sync"
	"time"

	"veylo/internal/kit/clock"
	"veylo/internal/kit/syncx"
)

// Options configures a Dispatcher.
type Options struct {
	// Main schedules fn on the UI thread.
	Main func(fn func())
	// Invalidate asks the window to redraw. It runs on the UI thread.
	Invalidate func()
	// Clock is the time source, for the frame limit. Nil uses real time.
	Clock clock.Clock
	// Frame is the minimum interval between rebuilds. Zero is 16ms, matching a
	// 60Hz display; the shell may set the measured refresh rate.
	Frame time.Duration
	// Dev enables per-function timing warnings.
	Dev bool
	// Warn receives slow-function reports in dev builds.
	Warn func(fn time.Duration)
}

// Dispatcher coalesces background updates into at most one rebuild per frame.
type Dispatcher struct {
	main       func(func())
	invalidate func()
	clock      clock.Clock
	frame      time.Duration
	dev        bool
	warn       func(time.Duration)

	mu        sync.Mutex
	queue     []func()
	keyed     map[any]func()
	keyOrder  []any
	scheduled bool
	stopped   bool
	lastDrain time.Time
	stopOnce  sync.Once
	stop      chan struct{}
}

func New(o Options) *Dispatcher {
	if o.Main == nil {
		o.Main = func(fn func()) { fn() }
	}
	if o.Invalidate == nil {
		o.Invalidate = func() {}
	}
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	if o.Frame <= 0 {
		o.Frame = 16 * time.Millisecond
	}
	if o.Warn == nil {
		o.Warn = func(time.Duration) {}
	}
	d := &Dispatcher{
		main: o.Main, invalidate: o.Invalidate, clock: o.Clock, frame: o.Frame,
		dev: o.Dev, warn: o.Warn, keyed: map[any]func(){}, stop: make(chan struct{}),
	}
	// The first frame may draw immediately.
	d.lastDrain = d.clock.Now().Add(-d.frame)
	return d
}

// Post runs fn on the UI thread before the next frame. Repeated posts in one
// frame run in order and rebuild once.
func (d *Dispatcher) Post(fn func()) {
	if fn == nil {
		return
	}
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		return
	}
	d.queue = append(d.queue, fn)
	d.mu.Unlock()
	d.schedule()
}

// PostKeyed is Post where only the latest function for key matters: progress
// bars, streaming text snapshots, panel trees. A second post with the same key
// replaces the first.
func (d *Dispatcher) PostKeyed(key any, fn func()) {
	if fn == nil {
		return
	}
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		return
	}
	if _, exists := d.keyed[key]; !exists {
		d.keyOrder = append(d.keyOrder, key)
	}
	d.keyed[key] = fn
	d.mu.Unlock()
	d.schedule()
}

// schedule arranges one main-thread drain if none is pending.
func (d *Dispatcher) schedule() {
	d.mu.Lock()
	if d.scheduled || d.stopped {
		d.mu.Unlock()
		return
	}
	d.scheduled = true
	d.mu.Unlock()
	d.main(d.drain)
}

// drain runs the queue, then invalidates once. If the previous frame is too
// recent, it defers to the next frame instead of rebuilding twice.
func (d *Dispatcher) drain() {
	d.mu.Lock()
	if d.stopped {
		d.scheduled = false
		d.mu.Unlock()
		return
	}
	wait := d.frame - d.clock.Since(d.lastDrain)
	if wait > 0 {
		d.mu.Unlock()
		d.after(wait, d.drain)
		return
	}
	fns := d.queue
	d.queue = nil
	for _, key := range d.keyOrder {
		if fn, ok := d.keyed[key]; ok {
			fns = append(fns, fn)
		}
	}
	d.keyed = map[any]func(){}
	d.keyOrder = nil
	d.mu.Unlock()

	for _, fn := range fns {
		fnStart := d.clock.Now()
		syncx.Recover(fn, func(any) {})
		if d.dev && d.clock.Since(fnStart) > time.Millisecond {
			d.warn(d.clock.Since(fnStart))
		}
	}
	d.invalidate()

	d.mu.Lock()
	d.lastDrain = d.clock.Now()
	d.scheduled = false
	// A post that came while the functions above ran saw scheduled true and
	// did not arrange a drain. Without this check it would sit here until the
	// next post, which is how a stream's final frame (the one that clears the
	// running state) can go missing.
	pending := len(d.queue) > 0 || len(d.keyed) > 0
	d.mu.Unlock()
	if pending {
		d.schedule()
	}
}

// after calls fn on the main thread once d elapses, or stops with the
// dispatcher.
func (d *Dispatcher) after(wait time.Duration, fn func()) {
	go func() {
		t := d.clock.NewTimer(wait)
		defer t.Stop()
		select {
		case <-t.C():
			d.main(fn)
		case <-d.stop:
		}
	}()
}

// Stop cancels pending work. It is safe to call more than once.
func (d *Dispatcher) Stop() {
	d.stopOnce.Do(func() {
		d.mu.Lock()
		d.stopped = true
		d.queue = nil
		d.keyed = map[any]func(){}
		d.keyOrder = nil
		d.mu.Unlock()
		close(d.stop)
	})
}
