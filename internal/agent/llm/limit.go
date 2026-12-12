package llm

import (
	"context"
	"errors"
	"sync"
	"time"
)

type LimiterConfig struct {
	RPM           int
	Burst         int
	MaxConcurrent int
	Cooldown      time.Duration
}

func DefaultLimiter() LimiterConfig {
	return LimiterConfig{RPM: 60, Burst: 5, MaxConcurrent: 4, Cooldown: 15 * time.Second}
}

type Limiter struct {
	cfg LimiterConfig

	mu     sync.Mutex
	tokens float64
	last   time.Time
	until  time.Time
	sem    chan struct{}
}

func NewLimiter(cfg LimiterConfig) *Limiter {
	def := DefaultLimiter()
	if cfg.RPM <= 0 {
		cfg.RPM = def.RPM
	}
	if cfg.Burst <= 0 {
		cfg.Burst = def.Burst
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = def.MaxConcurrent
	}
	if cfg.Cooldown <= 0 {
		cfg.Cooldown = def.Cooldown
	}
	return &Limiter{
		cfg: cfg, tokens: float64(cfg.Burst), last: time.Now(),
		sem: make(chan struct{}, cfg.MaxConcurrent),
	}
}

func (l *Limiter) Acquire(ctx context.Context) (func(), error) {
	if err := l.waitCooldown(ctx); err != nil {
		return nil, err
	}
	if err := l.waitToken(ctx); err != nil {
		return nil, err
	}
	select {
	case l.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	var once sync.Once
	return func() { once.Do(func() { <-l.sem }) }, nil
}

func (l *Limiter) waitCooldown(ctx context.Context) error {
	for {
		l.mu.Lock()
		until := l.until
		l.mu.Unlock()
		wait := time.Until(until)
		if wait <= 0 {
			return nil
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

func (l *Limiter) waitToken(ctx context.Context) error {
	for {
		l.mu.Lock()
		now := time.Now()
		elapsed := now.Sub(l.last).Seconds()
		l.last = now
		l.tokens += elapsed * float64(l.cfg.RPM) / 60
		if l.tokens > float64(l.cfg.Burst) {
			l.tokens = float64(l.cfg.Burst)
		}
		if l.tokens >= 1 {
			l.tokens--
			l.mu.Unlock()
			return nil
		}
		missing := 1 - l.tokens
		wait := time.Duration(missing * 60 / float64(l.cfg.RPM) * float64(time.Second))
		l.mu.Unlock()
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

func (l *Limiter) Penalize(err error) bool {
	var api *APIError
	if !errors.As(err, &api) || api.Status != 429 {
		return false
	}
	l.mu.Lock()
	until := time.Now().Add(l.cfg.Cooldown)
	if until.After(l.until) {
		l.until = until
	}
	l.mu.Unlock()
	return true
}

type Limited struct {
	P Provider
	L *Limiter
}

func (p *Limited) Family() Family { return p.P.Family() }

func (p *Limited) Models(ctx context.Context) ([]ModelInfo, error) { return p.P.Models(ctx) }

// Stream holds the concurrency slot until the stream closes, because reading a
// stream is the expensive part.
func (p *Limited) Stream(ctx context.Context, req Request) (Stream, error) {
	release, err := p.L.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	stream, err := p.P.Stream(ctx, req)
	if err != nil {
		release()
		p.L.Penalize(err)
		return nil, err
	}
	return &limitedStream{inner: stream, release: release}, nil
}

type limitedStream struct {
	inner   Stream
	release func()
}

func (s *limitedStream) Recv() (Chunk, error) { return s.inner.Recv() }

func (s *limitedStream) Close() error {
	err := s.inner.Close()
	s.release()
	return err
}
