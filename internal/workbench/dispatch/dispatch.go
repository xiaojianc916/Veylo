// mygo rebuilds the whole view on every update, so background work must not call
// the window directly: updates queue here and invalidate once per frame.
package dispatch

import (
	"sync"
	"time"

	"veylo/internal/kit/clock"
	"veylo/internal/kit/syncx"
)

type Options struct {
	Main       func(fn func())
	Invalidate func()
	Clock      clock.Clock
	Frame      time.Duration
	Dev        bool
	Warn       func(fn time.Duration)
}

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
	d.lastDrain = d.clock.Now().Add(-d.frame)
	return d
}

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
	pending := len(d.queue) > 0 || len(d.keyed) > 0
	d.mu.Unlock()
	if pending {
		d.schedule()
	}
}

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
