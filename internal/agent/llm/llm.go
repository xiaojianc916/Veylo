// Package llm is the model layer: the provider interface, registry, normalized
// stream, retry classification and cross-provider encoding rules. Adapters
// decode their wire format into one Chunk and keep proprietary data (Anthropic
// thinking signatures, OpenAI reasoning items) in core.Opaque unchanged, so a
// conversation can move between models without losing it.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/kit/errs"
)

// Family names a wire protocol.
type Family = core.Family

type Caps struct {
	Tools           bool
	ParallelTools   bool
	Vision          bool
	PromptCache     bool
	ReasoningLevels []string
	SchemaDialect   string
}

// Pricing is list price per million tokens.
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
	// Reasoning is a provider-specific effort name from Caps.ReasoningLevels.
	Reasoning string
	// Cache asks a provider with prompt caching to mark the stable prefix.
	Cache bool
	// Media loads an image part's bytes by blob hash. Nil makes image parts
	// render as a text placeholder.
	Media func(hash string) ([]byte, error)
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
	// ID is the provider's call id, complete on the first delta.
	ID   string
	Name string
	// Args is a fragment of the JSON arguments in order.
	Args string
}

type Chunk struct {
	Kind  StreamKind
	Text  string
	Call  *CallDelta
	Usage *core.TokenUsage
	// Reason is the provider's stop reason on StreamDone: "length",
	// "max_tokens", "tool_use", "end_turn", "stop". The loop uses it to
	// continue an answer that hit the output limit.
	Reason string
	// Opaque carries provider data decoded from the stream that the caller
	// must store with the message.
	Opaque *core.Opaque
}

type Stream interface {
	// Recv returns the next chunk or io.EOF at the end.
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

// RetryAfter reports the provider's own requested delay, when it sent one.
func (e *APIError) RetryAfter() time.Duration { return e.RetryDelay }

// ParseRetryAfter reads the Retry-After header in either of its forms: delay
// seconds or an HTTP date. Invalid values return zero.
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

// IsContextOverflow reports that the request exceeded the model's window, so
// the caller can compact and retry once instead of failing the turn.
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

// Retryable reports whether the error is worth retrying. Network errors and
// overloaded/rate-limited responses are; authentication and format errors are
// not.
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

type Registry struct {
	mu        sync.RWMutex
	providers map[Family]Provider
	models    map[Family][]ModelInfo
}

func NewRegistry() *Registry {
	return &Registry{providers: map[Family]Provider{}, models: map[Family][]ModelInfo{}}
}

func (r *Registry) Register(p Provider, models []ModelInfo) error {
	if p == nil || p.Family() == "" {
		return errs.Newf(errs.ErrInvalid, "provider has no family")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[p.Family()] = p
	r.models[p.Family()] = models
	return nil
}

// Use adds a provider that reports its models dynamically, with no static list.
func (r *Registry) Use(p Provider) { _ = r.Register(p, nil) }

func (r *Registry) Provider(family Family) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[family]
	return p, ok
}

// Models lists every known model, sorted by family then ID.
func (r *Registry) Models() []ModelInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []ModelInfo
	for _, list := range r.models {
		out = append(out, list...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Family != out[j].Family {
			return out[i].Family < out[j].Family
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (r *Registry) Lookup(family Family, model string) (ModelInfo, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, m := range r.models[family] {
		if m.ID == model {
			return m, true
		}
	}
	return ModelInfo{}, false
}

// Calls accumulates streaming tool-call fragments into complete calls.
type Calls struct {
	order []int
	byIdx map[int]*core.ToolCall
	args  map[int]*strings.Builder
	names map[int]string
}

func NewCalls() *Calls {
	return &Calls{byIdx: map[int]*core.ToolCall{}, args: map[int]*strings.Builder{}, names: map[int]string{}}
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

// Complete finalizes the calls in stream order.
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

// RetryPolicy bounds retries. Zero fields take the defaults below.
type RetryPolicy struct {
	// MaxAttempts includes the first attempt. Zero means 3.
	MaxAttempts int
	// BaseDelay is the first backoff. Zero means 500ms.
	BaseDelay time.Duration
	// RetryAfter, when non-zero, overrides the delay for the next retry.
	RetryAfter time.Duration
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
			// A provider that says when to come back wins over our backoff.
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
