// Hooks can tighten a decision or, at user level, relax an Ask into an Allow,
// but never widen a Deny or a hard boundary, and a broken hook makes the app ask
// more, never less.
package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/kit/errs"
)

type Event string

const (
	SessionStart       Event = "SessionStart"
	SessionEnd         Event = "SessionEnd"
	UserPromptSubmit   Event = "UserPromptSubmit"
	PreToolUse         Event = "PreToolUse"
	PostToolUse        Event = "PostToolUse"
	PostToolUseFailure Event = "PostToolUseFailure"
	PermissionRequest  Event = "PermissionRequest"
	PreCompact         Event = "PreCompact"
	PostCompact        Event = "PostCompact"
	SubagentStart      Event = "SubagentStart"
	SubagentStop       Event = "SubagentStop"
	Stop               Event = "Stop"
)

type Source uint8

const (
	SourceUser Source = iota
	SourceWorkspace
	SourcePlugin
)

func (s Source) String() string {
	switch s {
	case SourceUser:
		return "user"
	case SourceWorkspace:
		return "workspace"
	}
	return "plugin"
}

type Decision uint8

const (
	DecisionNone Decision = iota
	DecisionAllow
	DecisionAsk
	DecisionDeny
)

type Input struct {
	Event   Event
	Session core.SessionID
	Turn    core.TurnID
	Tool    string
	Args    json.RawMessage
	Prompt  string
	Result  string
	IsError bool
}

type Output struct {
	Decision Decision
	Reason   string
	Args     json.RawMessage
	Context  string
	Continue bool
}

type Hook interface {
	ID() string
	Source() Source
	Events() []Event
	FailureBlock() bool
	Invoke(ctx context.Context, in Input) (Output, error)
}

type Func struct {
	HookID     string
	HookSource Source
	HookEvents []Event
	Block      bool
	Fn         func(ctx context.Context, in Input) (Output, error)
}

func (f Func) ID() string { return f.HookID }

func (f Func) Source() Source { return f.HookSource }

func (f Func) Events() []Event { return f.HookEvents }

func (f Func) FailureBlock() bool { return f.Block }

func (f Func) Invoke(ctx context.Context, in Input) (Output, error) { return f.Fn(ctx, in) }

type Options struct {
	TrustedWorkspace bool
	Headless         bool
	Timeout          time.Duration
	Budget           time.Duration
	MaxContext       int
	MaxFailures      int
	OnDisabled       func(hookID string)
}

type Diagnostic struct {
	Hook    string
	Event   Event
	Message string
}

type Result struct {
	Decision    Decision
	Reason      string
	Args        json.RawMessage
	Context     string
	Continue    bool
	Diagnostics []Diagnostic
	AllowByUser bool
}

type Set struct {
	opts Options

	mu       sync.Mutex
	hooks    []Hook
	failures map[string]int
	disabled map[string]bool
	stops    map[core.TurnID]int
}

func NewSet(opts Options) *Set {
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Second
	}
	if opts.Budget <= 0 {
		opts.Budget = 30 * time.Second
	}
	if opts.MaxContext <= 0 {
		opts.MaxContext = 4 << 10
	}
	if opts.MaxFailures <= 0 {
		opts.MaxFailures = 5
	}
	return &Set{
		opts: opts, failures: map[string]int{},
		disabled: map[string]bool{}, stops: map[core.TurnID]int{},
	}
}

func (s *Set) Add(h Hook) error {
	if h == nil || h.ID() == "" {
		return errs.Newf(errs.ErrInvalid, "hook needs an ID")
	}
	if h.Source() != SourceUser && h.FailureBlock() {
		return errs.Newf(errs.ErrDenied, "hook %s: only user hooks may block on failure", h.ID())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.hooks {
		if existing.ID() == h.ID() {
			return errs.Newf(errs.ErrExists, "hook %s", h.ID())
		}
	}
	s.hooks = append(s.hooks, h)
	return nil
}

func (s *Set) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, h := range s.hooks {
		if h.ID() == id {
			s.hooks = append(s.hooks[:i], s.hooks[i+1:]...)
			break
		}
	}
	delete(s.failures, id)
	delete(s.disabled, id)
}

func (s *Set) Disabled(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.disabled[id]
}

func (s *Set) For(event Event) []Hook {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Hook
	for _, h := range s.hooks {
		if s.disabled[h.ID()] {
			continue
		}
		if h.Source() == SourceWorkspace && !s.opts.TrustedWorkspace {
			continue
		}
		for _, e := range h.Events() {
			if e == event {
				out = append(out, h)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Source() != out[j].Source() {
			return out[i].Source() < out[j].Source()
		}
		return out[i].ID() < out[j].ID()
	})
	return out
}

func (s *Set) Run(ctx context.Context, event Event, in Input) Result {
	in.Event = event
	budgetCtx, cancel := context.WithTimeout(ctx, s.opts.Budget)
	defer cancel()

	var res Result
	appended := 0
	for _, h := range s.For(event) {
		limit := s.opts.Timeout
		if o, ok := h.(interface{ TimeoutOverride() time.Duration }); ok {
			if custom := o.TimeoutOverride(); custom > 0 {
				limit = custom
			}
		}
		hookCtx, hookCancel := context.WithTimeout(budgetCtx, limit)
		out, err := h.Invoke(hookCtx, in)
		hookCancel()
		if err != nil {
			s.recordFailure(h)
			res.Diagnostics = append(res.Diagnostics, Diagnostic{Hook: h.ID(), Event: event, Message: err.Error()})
			if event == PreToolUse {
				// A broken hook must never make the app less careful.
				if h.Source() == SourceUser && h.FailureBlock() {
					return merge(res, Result{Decision: DecisionDeny, Reason: fmt.Sprintf("hook %s failed and blocks on failure", h.ID())})
				}
				if s.opts.Headless {
					res.Decision = stricter(res.Decision, DecisionDeny)
					res.Reason = fmt.Sprintf("hook %s failed", h.ID())
				} else {
					res.Decision = stricter(res.Decision, DecisionAsk)
					res.Reason = fmt.Sprintf("hook %s failed", h.ID())
				}
			}
			continue
		}
		s.recordSuccess(h)
		if out.Args != nil && event == PreToolUse {
			res.Args = out.Args
			in.Args = out.Args
		}
		if out.Context != "" {
			room := s.opts.MaxContext - appended
			if room > 0 {
				text := out.Context
				if len(text) > room {
					text = text[:room]
				}
				if res.Context != "" {
					res.Context += "\n"
				}
				res.Context += text
				appended += len(text)
			}
		}
		if out.Continue {
			res.Continue = true
		}
		switch out.Decision {
		case DecisionDeny:
			res.Decision = DecisionDeny
			res.Reason = out.Reason
			return res
		case DecisionAsk:
			res.Decision = stricter(res.Decision, DecisionAsk)
			if out.Reason != "" {
				res.Reason = out.Reason
			}
		case DecisionAllow:
			if h.Source() == SourceUser {
				res.AllowByUser = true
			}
		}
	}
	if res.AllowByUser && res.Decision == DecisionNone {
		res.Decision = DecisionAllow
	}
	if res.Decision == DecisionAllow && !res.AllowByUser {
		res.Decision = DecisionNone
	}
	return res
}

func (s *Set) StopRun(ctx context.Context, in Input) Result {
	res := s.Run(ctx, Stop, in)
	if !res.Continue {
		return res
	}
	s.mu.Lock()
	count := s.stops[in.Turn]
	if count >= 3 {
		s.mu.Unlock()
		res.Continue = false
		res.Diagnostics = append(res.Diagnostics, Diagnostic{Hook: "stop", Event: Stop, Message: "continuation limit reached"})
		return res
	}
	s.stops[in.Turn] = count + 1
	s.mu.Unlock()
	return res
}

func merge(a, b Result) Result {
	a.Decision = stricter(a.Decision, b.Decision)
	if b.Reason != "" {
		a.Reason = b.Reason
	}
	return a
}

func stricter(a, b Decision) Decision {
	if b > a {
		return b
	}
	return a
}

func (s *Set) recordFailure(h Hook) {
	s.mu.Lock()
	s.failures[h.ID()]++
	disabled := false
	if s.failures[h.ID()] >= s.opts.MaxFailures && !s.disabled[h.ID()] {
		s.disabled[h.ID()] = true
		disabled = true
	}
	s.mu.Unlock()
	if disabled && s.opts.OnDisabled != nil {
		s.opts.OnDisabled(h.ID())
	}
}

func (s *Set) recordSuccess(h Hook) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures[h.ID()] = 0
}
