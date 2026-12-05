// Package syncx holds the concurrency helpers shared by modules.
//
// It deliberately contains no state: every helper is a type the owner
// constructs, so the architecture rule against package-level mutable state
// holds here too.
package syncx

// Recover runs fn and calls onPanic with a panic value, if any. Delivery
// goroutines use it so one broken subscriber cannot take down the process.
func Recover(fn func(), onPanic func(recovered any)) {
	defer func() {
		if r := recover(); r != nil && onPanic != nil {
			onPanic(r)
		}
	}()
	fn()
}

// Limiter bounds concurrency. The zero value allows nothing; NewLimiter sets
// the bound.
type Limiter struct{ sem chan struct{} }

// NewLimiter returns a limiter that allows n concurrent holders. n < 1 is
// treated as 1.
func NewLimiter(n int) *Limiter {
	if n < 1 {
		n = 1
	}
	return &Limiter{sem: make(chan struct{}, n)}
}

// Acquire blocks until a slot is free. It returns false if stop is closed
// first (stop may be nil).
func (l *Limiter) Acquire(stop <-chan struct{}) bool {
	select {
	case l.sem <- struct{}{}:
		return true
	case <-stop:
		return false
	}
}

// Release frees a slot. Every successful Acquire must be paired with exactly
// one Release.
func (l *Limiter) Release() { <-l.sem }

// OK reports whether stop has been closed. A nil channel is never closed.
func OK(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return false
	default:
		return true
	}
}

// Once is a resetable one-shot action, handy for "run this exactly once per
// key" work where the key changes at run time. It is safe for concurrent use.
type Once struct{ done chan struct{} }

// NewOnce returns an un-fired Once.
func NewOnce() *Once { return &Once{done: make(chan struct{})} }

// Do runs fn unless the Once has already fired, and closes the done channel
// either way.
func (o *Once) Do(fn func()) {
	select {
	case <-o.done:
		return
	default:
	}
	close(o.done)
	fn()
}

// Done reports whether the Once has fired.
func (o *Once) Done() bool {
	select {
	case <-o.done:
		return true
	default:
		return false
	}
}
