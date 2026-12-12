package syncx

func Recover(fn func(), onPanic func(recovered any)) {
	defer func() {
		if r := recover(); r != nil && onPanic != nil {
			onPanic(r)
		}
	}()
	fn()
}

type Limiter struct{ sem chan struct{} }

func NewLimiter(n int) *Limiter {
	if n < 1 {
		n = 1
	}
	return &Limiter{sem: make(chan struct{}, n)}
}

func (l *Limiter) Acquire(stop <-chan struct{}) bool {
	select {
	case l.sem <- struct{}{}:
		return true
	case <-stop:
		return false
	}
}

func (l *Limiter) Release() { <-l.sem }

func OK(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return false
	default:
		return true
	}
}

type Once struct{ done chan struct{} }

func NewOnce() *Once { return &Once{done: make(chan struct{})} }

func (o *Once) Do(fn func()) {
	select {
	case <-o.done:
		return
	default:
	}
	close(o.done)
	fn()
}

func (o *Once) Done() bool {
	select {
	case <-o.done:
		return true
	default:
		return false
	}
}
