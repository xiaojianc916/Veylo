package llm_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"poietica/internal/agent/llm"
)

func TestLimiterBurstAndTokenWait(t *testing.T) {
	l := llm.NewLimiter(llm.LimiterConfig{RPM: 600, Burst: 2, MaxConcurrent: 4})
	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
	release, err = l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
	// The bucket is empty; a 20ms deadline is shorter than the 100ms refill.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := l.Acquire(ctx); err == nil {
		t.Fatal("empty bucket did not wait")
	}
}

func TestLimiterConcurrencyCap(t *testing.T) {
	l := llm.NewLimiter(llm.LimiterConfig{RPM: 6000, Burst: 10, MaxConcurrent: 1})
	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := l.Acquire(ctx); err == nil {
		t.Fatal("second stream was not capped")
	}
	release()
	release2, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatalf("slot was not released: %v", err)
	}
	release2()
}

func TestLimiterCooldownAfter429(t *testing.T) {
	l := llm.NewLimiter(llm.LimiterConfig{RPM: 6000, Burst: 10, MaxConcurrent: 4, Cooldown: 50 * time.Millisecond})
	if !l.Penalize(&llm.APIError{Status: 429}) {
		t.Fatal("429 did not start a cooldown")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := l.Acquire(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cooldown did not block: %v", err)
	}
	// After the cooldown the next request proceeds.
	time.Sleep(60 * time.Millisecond)
	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatalf("cooldown did not end: %v", err)
	}
	release()
}

type limiterProvider struct {
	streams int
	err     error
}

func (p *limiterProvider) Family() llm.Family { return "test" }

func (p *limiterProvider) Models(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "test"}}, nil
}

func (p *limiterProvider) Stream(context.Context, llm.Request) (llm.Stream, error) {
	p.streams++
	if p.err != nil {
		return nil, p.err
	}
	return &limitStream{}, nil
}

type limitStream struct{ closed bool }

func (s *limitStream) Recv() (llm.Chunk, error) { return llm.Chunk{}, io.EOF }
func (s *limitStream) Close() error             { s.closed = true; return nil }

func TestLimitedPenalizes429AndHoldsSlot(t *testing.T) {
	inner := &limiterProvider{err: &llm.APIError{Status: 429}}
	l := llm.NewLimiter(llm.LimiterConfig{RPM: 6000, Burst: 10, MaxConcurrent: 1, Cooldown: 40 * time.Millisecond})
	p := &llm.Limited{P: inner, L: l}
	if _, err := p.Stream(context.Background(), llm.Request{}); err == nil {
		t.Fatal("expected the provider error")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := p.Stream(ctx, llm.Request{}); err == nil {
		t.Fatal("429 did not cool the profile down")
	}

	inner.err = nil
	l2 := llm.NewLimiter(llm.LimiterConfig{RPM: 6000, Burst: 10, MaxConcurrent: 1})
	p2 := &llm.Limited{P: inner, L: l2}
	stream, err := p2.Stream(context.Background(), llm.Request{})
	if err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel2()
	if _, err := p2.Stream(ctx2, llm.Request{}); err == nil {
		t.Fatal("open stream did not hold the slot")
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	stream2, err := p2.Stream(context.Background(), llm.Request{})
	if err != nil {
		t.Fatalf("slot was not released: %v", err)
	}
	_ = stream2.Close()
}
