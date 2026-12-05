package model

import (
	"context"
	"sort"
	"strings"
	"time"

	"poietica/internal/agent/providers"
	"poietica/internal/domain"
)

// RetryPolicy controls provider retries before any content arrives.
type RetryPolicy struct {
	Attempts    int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	ShouldRetry func(error) bool
}

// DefaultRetryPolicy retries three times with exponential backoff.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		Attempts:    3,
		BaseDelay:   800 * time.Millisecond,
		MaxDelay:    8 * time.Second,
		ShouldRetry: providers.Retryable,
	}
}

// Stream opens a provider stream with retry. Once a stream is returned,
// failures are the caller's responsibility: partial output has already been
// shown and must not be silently replayed.
func Stream(ctx context.Context, client providers.Client, req providers.Request, policy RetryPolicy) (<-chan providers.Event, error) {
	if policy.Attempts <= 0 {
		policy = DefaultRetryPolicy()
	}
	if policy.ShouldRetry == nil {
		policy.ShouldRetry = providers.Retryable
	}
	delay := policy.BaseDelay
	if delay <= 0 {
		delay = 500 * time.Millisecond
	}
	var last error
	for attempt := 0; attempt < policy.Attempts; attempt++ {
		ch, err := client.Stream(ctx, req)
		if err == nil {
			return ch, nil
		}
		last = err
		if !policy.ShouldRetry(err) || attempt == policy.Attempts-1 {
			break
		}
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
		delay *= 2
		if policy.MaxDelay > 0 && delay > policy.MaxDelay {
			delay = policy.MaxDelay
		}
	}
	return nil, last
}

// Result is a fully collected model response.
type Result struct {
	Text      string
	Reasoning string
	ToolCalls []providers.ToolCall
	Usage     domain.Usage
	Error     error
}

// Collect drains a stream into a Result. It is used by summarizers, title
// generation, and subagent final reports; the main turn consumes the stream
// incrementally instead.
func Collect(ctx context.Context, stream <-chan providers.Event) Result {
	var out Result
	var text, reasoning strings.Builder
	type pending struct {
		index int
		id    string
		name  string
		args  strings.Builder
	}
	byIndex := map[int]*pending{}
	var order []int
	for ev := range stream {
		switch ev.Type {
		case providers.EventText:
			text.WriteString(ev.Text)
		case providers.EventReasoning:
			reasoning.WriteString(ev.Text)
		case providers.EventToolCallStart:
			p := &pending{index: ev.Index, id: ev.ID, name: ev.Name}
			byIndex[ev.Index] = p
			order = append(order, ev.Index)
		case providers.EventToolCallDelta:
			if p := byIndex[ev.Index]; p != nil {
				p.args.WriteString(ev.ArgumentsDelta)
			}
		case providers.EventToolCallEnd:
			p := byIndex[ev.Index]
			if p == nil {
				p = &pending{index: ev.Index}
				byIndex[ev.Index] = p
				order = append(order, ev.Index)
			}
			if ev.ID != "" {
				p.id = ev.ID
			}
			if ev.Name != "" {
				p.name = ev.Name
			}
			if ev.ArgumentsDelta != "" {
				p.args.Reset()
				p.args.WriteString(ev.ArgumentsDelta)
			}
		case providers.EventUsage:
			if ev.Usage != nil {
				if ev.Usage.Input > out.Usage.Input {
					out.Usage.Input = ev.Usage.Input
				}
				if ev.Usage.Output > out.Usage.Output {
					out.Usage.Output = ev.Usage.Output
				}
			}
		case providers.EventError:
			out.Error = ev.Err
		case providers.EventDone:
		}
	}
	out.Text = text.String()
	out.Reasoning = reasoning.String()
	if err := ctx.Err(); err != nil {
		out.Error = err
	}
	sort.Ints(order)
	for _, idx := range order {
		p := byIndex[idx]
		args := strings.TrimSpace(p.args.String())
		if args == "" {
			args = "{}"
		}
		id := p.id
		if id == "" {
			id = domain.NewID("call")
		}
		out.ToolCalls = append(out.ToolCalls, providers.ToolCall{ID: id, Name: p.name, Arguments: args})
	}
	return out
}

// Summarizer adapts a provider client to compact.Summarizer.
type Summarizer struct {
	Client    providers.Client
	Model     string
	MaxTokens int
}

// Summarize runs one text-only compaction request.
func (s Summarizer) Summarize(ctx context.Context, system, prompt string) (string, error) {
	if s.Client == nil {
		return "", context.Canceled
	}
	max := s.MaxTokens
	if max <= 0 {
		max = 4096
	}
	stream, err := Stream(ctx, s.Client, providers.Request{
		Model: s.Model, System: system,
		Messages:  []providers.Message{{Role: "user", Content: prompt}},
		MaxTokens: max,
	}, DefaultRetryPolicy())
	if err != nil {
		return "", err
	}
	res := Collect(ctx, stream)
	if res.Error != nil {
		return "", res.Error
	}
	return res.Text, nil
}
