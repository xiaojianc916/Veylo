package app

import (
	"context"
	"io"
	"sync"
	"time"

	"veylo/internal/agent/llm"
)

// modelTraceCap bounds the in-memory request log; the inspector is a dev tool,
// not a durable record.
const modelTraceCap = 100

// modelRequest is one provider stream call, summarized for the dev inspector.
// The prompt and completion text are deliberately absent: the inspector shows
// timings, counts, usage and failures, while the session event stream already
// persists the model-visible messages.
type modelRequest struct {
	At        time.Time
	Model     string
	Messages  int
	Tools     int
	Reasoning string
	Chunks    int
	UsageIn   int
	UsageOut  int
	Elapsed   time.Duration
	Done      bool
	Err       string
}

// modelTrace keeps the newest request summaries. The session goroutine appends
// and the UI thread snapshots, so it has its own lock.
type modelTrace struct {
	mu   sync.Mutex
	last []modelRequest
}

func (t *modelTrace) add(r modelRequest) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.last = append(t.last, r)
	if len(t.last) > modelTraceCap {
		t.last = append(t.last[:0:0], t.last[len(t.last)-modelTraceCap:]...)
	}
}

func (t *modelTrace) snapshot() []modelRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]modelRequest(nil), t.last...)
}

// tracedProvider records every Stream call. It is transparent to the runtime.
type tracedProvider struct {
	inner llm.Provider
	trace *modelTrace
}

func (p tracedProvider) Family() llm.Family { return p.inner.Family() }

func (p tracedProvider) Models(ctx context.Context) ([]llm.ModelInfo, error) {
	return p.inner.Models(ctx)
}

func (p tracedProvider) Stream(ctx context.Context, req llm.Request) (llm.Stream, error) {
	rec := modelRequest{
		At: time.Now(), Model: req.Model, Messages: len(req.Messages),
		Tools: len(req.Tools), Reasoning: req.Reasoning,
	}
	stream, err := p.inner.Stream(ctx, req)
	if err != nil {
		rec.Elapsed = time.Since(rec.At)
		rec.Err = err.Error()
		p.trace.add(rec)
		return nil, err
	}
	return &tracedStream{inner: stream, trace: p.trace, rec: rec}, nil
}

// tracedStream counts chunks and records the outcome once.
type tracedStream struct {
	inner llm.Stream
	trace *modelTrace
	rec   modelRequest
	once  sync.Once
}

func (s *tracedStream) Recv() (llm.Chunk, error) {
	chunk, err := s.inner.Recv()
	switch {
	case err == nil:
		s.rec.Chunks++
		if chunk.Usage != nil {
			s.rec.UsageIn, s.rec.UsageOut = chunk.Usage.InputTokens, chunk.Usage.OutputTokens
		}
	case err == io.EOF:
		s.finish(true, "")
	default:
		s.finish(false, err.Error())
	}
	return chunk, err
}

func (s *tracedStream) Close() error {
	// Closing before EOF is a cancellation; record it so a truncated request
	// is visible instead of looking like a hung call.
	s.finish(false, "closed")
	return s.inner.Close()
}

func (s *tracedStream) finish(done bool, errText string) {
	s.once.Do(func() {
		s.rec.Done = done
		s.rec.Err = errText
		s.rec.Elapsed = time.Since(s.rec.At)
		s.trace.add(s.rec)
	})
}
