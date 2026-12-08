package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
)

// TestTracedProviderRecordsRequests proves the dev inspector sees every
// provider call: model, message and tool counts, chunks, and completion.
func TestTracedProviderRecordsRequests(t *testing.T) {
	trace := &modelTrace{}
	p := tracedProvider{inner: &chatProvider{replies: []string{"hello"}}, trace: trace}
	stream, err := p.Stream(context.Background(), llm.Request{
		Model: "fake-model", Messages: []core.Message{{}}, Tools: []llm.ToolSchema{{Name: "read"}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	for {
		if _, err := stream.Recv(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("Recv: %v", err)
		}
	}
	recs := trace.snapshot()
	if len(recs) != 1 {
		t.Fatalf("records = %d", len(recs))
	}
	r := recs[0]
	if r.Model != "fake-model" || r.Messages != 1 || r.Tools != 1 {
		t.Fatalf("record = %+v", r)
	}
	if !r.Done || r.Err != "" || r.Chunks != 1 {
		t.Fatalf("record = %+v", r)
	}
}

// TestTracedProviderRecordsFailure checks a refused call is visible with its
// error instead of silently missing from the inspector.
func TestTracedProviderRecordsFailure(t *testing.T) {
	trace := &modelTrace{}
	p := tracedProvider{inner: &failingProvider{err: errors.New("quota exceeded")}, trace: trace}
	if _, err := p.Stream(context.Background(), llm.Request{Model: "fake-model"}); err == nil {
		t.Fatal("a failing provider returned no error")
	}
	recs := trace.snapshot()
	if len(recs) != 1 || !strings.Contains(recs[0].Err, "quota exceeded") {
		t.Fatalf("records = %+v", recs)
	}
}

// TestTracedStreamCloseIsRecorded checks a cancelled stream is logged once, so
// it does not look like a request that never finished.
func TestTracedStreamCloseIsRecorded(t *testing.T) {
	trace := &modelTrace{}
	p := tracedProvider{inner: &chatProvider{}, trace: trace}
	stream, err := p.Stream(context.Background(), llm.Request{Model: "m"})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	recs := trace.snapshot()
	if len(recs) != 1 || recs[0].Done || recs[0].Err != "closed" {
		t.Fatalf("records = %+v", recs)
	}
}
