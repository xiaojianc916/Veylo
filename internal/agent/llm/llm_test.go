package llm_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/llm"
)

func TestCallsAccumulateFragments(t *testing.T) {
	c := llm.NewCalls()
	c.Add(llm.CallDelta{Index: 0, ID: "a", Name: "read", Args: `{"pa`})
	c.Add(llm.CallDelta{Index: 0, Args: `th":"x"}`})
	c.Add(llm.CallDelta{Index: 1, Name: "edit", Args: `{}`})
	calls := c.Complete()
	if len(calls) != 2 {
		t.Fatalf("calls = %+v", calls)
	}
	if calls[0].Name != "read" || string(calls[0].Args) != `{"path":"x"}` {
		t.Fatalf("first = %+v", calls[0])
	}
	if calls[1].Name != "edit" {
		t.Fatalf("second = %+v", calls[1])
	}
	if calls[0].ID == calls[1].ID {
		t.Fatal("call IDs are not unique")
	}
}

func TestProviderIDIsDeterministicAndSafe(t *testing.T) {
	id := core.NewCallID()
	a := llm.ProviderID(id)
	b := llm.ProviderID(id)
	if a != b {
		t.Fatalf("provider IDs differ: %q %q", a, b)
	}
	for _, r := range a {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-'
		if !ok {
			t.Fatalf("unsafe character %q in %q", r, a)
		}
	}
}

func TestCompatibleOpaque(t *testing.T) {
	o := &core.Opaque{Family: core.FamilyAnthropic, Model: "claude", Kind: "thinking"}
	if !llm.CompatibleOpaque(o, core.FamilyAnthropic, "claude") {
		t.Fatal("same family and model rejected")
	}
	if llm.CompatibleOpaque(o, core.FamilyAnthropic, "claude-other") {
		t.Fatal("different model accepted")
	}
	if llm.CompatibleOpaque(o, core.FamilyOpenAIChat, "claude") {
		t.Fatal("different family accepted")
	}
	if llm.CompatibleOpaque(nil, core.FamilyAnthropic, "claude") {
		t.Fatal("nil opaque accepted")
	}
}

func TestRetryStopsOnSuccess(t *testing.T) {
	attempts := 0
	err := llm.Retry(context.Background(), llm.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond}, func(context.Context) error {
		attempts++
		return nil
	})
	if err != nil || attempts != 1 {
		t.Fatalf("attempts = %d, err = %v", attempts, err)
	}
}

func TestRetryRetriesRetryableErrors(t *testing.T) {
	attempts := 0
	err := llm.Retry(context.Background(), llm.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond}, func(context.Context) error {
		attempts++
		if attempts < 3 {
			return &llm.APIError{Status: 429, Message: "slow down", Retryable: true}
		}
		return nil
	})
	if err != nil || attempts != 3 {
		t.Fatalf("attempts = %d, err = %v", attempts, err)
	}
}

func TestRetryDoesNotRetryFatalErrors(t *testing.T) {
	attempts := 0
	fatal := &llm.APIError{Status: 401, Message: "bad key"}
	err := llm.Retry(context.Background(), llm.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond}, func(context.Context) error {
		attempts++
		return fatal
	})
	if attempts != 1 {
		t.Fatalf("retried a fatal error %d times", attempts)
	}
	if !errors.Is(err, fatal) {
		t.Fatalf("err = %v", err)
	}
}

func TestRetryStopsOnContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	attempts := 0
	_ = llm.Retry(ctx, llm.RetryPolicy{MaxAttempts: 5, BaseDelay: time.Hour}, func(context.Context) error {
		attempts++
		return &llm.APIError{Status: 500, Retryable: true}
	})
	if attempts > 1 {
		t.Fatalf("attempts after cancellation = %d", attempts)
	}
}

// ensure the io import is used by compile-time assertions of Stream.
var _ llm.Stream = (*fakeStream)(nil)

type fakeStream struct{}

func (fakeStream) Recv() (llm.Chunk, error) { return llm.Chunk{}, io.EOF }
func (fakeStream) Close() error             { return nil }

var _ = json.Marshal
