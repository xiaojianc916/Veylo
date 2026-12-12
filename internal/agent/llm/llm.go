package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"veylo/internal/agent/core"
)

type Family = core.Family

type Caps struct {
	Tools           bool
	ParallelTools   bool
	Vision          bool
	PromptCache     bool
	ReasoningLevels []string
	SchemaDialect   string
}

type Pricing struct {
	InputPerMTok  float64
	OutputPerMTok float64
	Currency      string
}

type ModelInfo struct {
	ID            string
	Family        Family
	DisplayName   string
	ContextWindow int
	MaxOutput     int
	Caps          Caps
	Pricing       Pricing
}

type ToolSchema struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

type Request struct {
	Model       string
	System      string
	Messages    []core.Message
	Tools       []ToolSchema
	MaxTokens   int
	Temperature float64
	Reasoning   string
	Cache       bool
	Media       func(hash string) ([]byte, error)
}

type StreamKind uint8

const (
	StreamText StreamKind = iota
	StreamReasoning
	StreamCall
	StreamUsage
	StreamDone
)

type CallDelta struct {
	Index int
	ID    string
	Name  string
	Args  string
}

type Chunk struct {
	Kind   StreamKind
	Text   string
	Call   *CallDelta
	Usage  *core.TokenUsage
	Reason string
	Opaque *core.Opaque
}

type Stream interface {
	Recv() (Chunk, error)
	Close() error
}

type Provider interface {
	Family() Family
	Models(ctx context.Context) ([]ModelInfo, error)
	Stream(ctx context.Context, req Request) (Stream, error)
}

type APIError struct {
	Status     int
	Code       string
	Message    string
	Retryable  bool
	RetryDelay time.Duration
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s: %s (HTTP %d)", e.Code, e.Message, e.Status)
	}
	return fmt.Sprintf("%s (HTTP %d)", e.Message, e.Status)
}

func (e *APIError) RetryAfter() time.Duration { return e.RetryDelay }

func ParseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds <= 0 {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		if d := at.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}

func IsContextOverflow(err error) bool {
	var api *APIError
	if !errors.As(err, &api) {
		return false
	}
	text := strings.ToLower(api.Message + " " + api.Code)
	for _, needle := range []string{
		"context length", "context window", "too many tokens", "maximum context",
		"prompt is too long", "input is too long", "reduce the length",
	} {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func Retryable(err error) bool {
	if err == nil {
		return false
	}
	var api *APIError
	if errors.As(err, &api) {
		return api.Retryable
	}
	var long *longError
	return !errors.As(err, &long)
}

type longError struct{ error }

type Calls struct {
	order []int
	byIdx map[int]*core.ToolCall
	args  map[int]*strings.Builder
}

func NewCalls() *Calls {
	return &Calls{byIdx: map[int]*core.ToolCall{}, args: map[int]*strings.Builder{}}
}

func (c *Calls) Add(d CallDelta) {
	call, ok := c.byIdx[d.Index]
	if !ok {
		call = &core.ToolCall{ID: core.NewCallID()}
		c.byIdx[d.Index] = call
		c.args[d.Index] = &strings.Builder{}
		c.order = append(c.order, d.Index)
	}
	if d.Name != "" {
		call.Name = d.Name
	}
	if d.Args != "" {
		c.args[d.Index].WriteString(d.Args)
	}
}

func (c *Calls) Complete() []core.ToolCall {
	out := make([]core.ToolCall, 0, len(c.order))
	for _, idx := range c.order {
		call := c.byIdx[idx]
		args := c.args[idx].String()
		if args == "" {
			args = "{}"
		}
		call.Args = json.RawMessage(args)
		out = append(out, *call)
	}
	return out
}

type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	RetryAfter  time.Duration
}

// Retry calls fn until it succeeds, the context ends, or the policy stops.
// The caller must ensure no content has been received: retrying after a
// partial answer would duplicate tool calls.
func Retry(ctx context.Context, p RetryPolicy, fn func(ctx context.Context) error) error {
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = 3
	}
	if p.BaseDelay <= 0 {
		p.BaseDelay = 500 * time.Millisecond
	}
	var last error
	for attempt := 0; attempt < p.MaxAttempts; attempt++ {
		if err := fn(ctx); err != nil {
			last = err
			if !Retryable(err) {
				return err
			}
			delay := p.BaseDelay << attempt
			if p.RetryAfter > 0 {
				delay = p.RetryAfter
			}
			if a, ok := err.(interface{ RetryAfter() time.Duration }); ok {
				if d := a.RetryAfter(); d > 0 {
					delay = d
				}
			}
			t := time.NewTimer(delay)
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			}
			continue
		}
		return nil
	}
	return last
}
