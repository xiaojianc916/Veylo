// Package hook runs extension hooks: automatic formatting, notifications,
// team checks, context injection.
//
// Hooks are not the permission system: they can tighten a decision or, at user
// level, relax an Ask into an Allow, but never widen a Deny or a hard boundary,
// and a broken hook makes the app ask more, never less.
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

// Source says where a hook was configured. Only user hooks may allow, and only
// user hooks may declare failure: block.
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
	// DecisionNone has no opinion.
	DecisionNone Decision = iota
	DecisionAllow
	DecisionAsk
	DecisionDeny
)

// Input is what a hook sees. It never includes host internals.
type Input struct {
	Event   Event
	Session core.SessionID
	Turn    core.TurnID
	// Tool and Args apply to tool events; Args may be rewritten by PreToolUse.
	Tool string
	Args json.RawMessage
	// Prompt is the user's text for UserPromptSubmit.
	Prompt string
	// Result is the tool output for PostToolUse.
	Result  string
	IsError bool
}

type Output struct {
	Decision Decision
	Reason   string
	// Args, when non-nil for PreToolUse, replaces the call's arguments. They
	// are validated again after the rewrite.
	Args json.RawMessage
	// Context is text appended to the model's context.
	Context string
	// Continue asks the turn to run once more; Stop honors it up to three
	// times per turn.
	Continue bool
}

type Hook interface {
	ID() string
	Source() Source
	Events() []Event
	// FailureBlock reports that a failure should deny instead of upgrading to
	// Ask. Only user hooks may set it.
	FailureBlock() bool
	Invoke(ctx context.Context, in Input) (Output, error)
}

// Func is a hook built from a function, for tests and simple hooks.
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
	// TrustedWorkspace gates workspace hooks: untrusted folders contribute
	// none.
	TrustedWorkspace bool
	// Headless makes a failed PreToolUse deny instead of ask.
	Headless bool
	// Timeout bounds one hook. Zero means 10s.
	Timeout time.Duration
	// Budget bounds all hooks of one call. Zero means 30s.
	Budget time.Duration
	// MaxContext bounds appended context per call. Zero means 4 KiB.
	MaxContext int
	// MaxFailures disables a hook after that many consecutive failures. Zero
	// means 5.
	MaxFailures int
	// OnDisabled is called once when repeated failures disable a hook, so the
	// user learns why their check stopped running.
	OnDisabled func(hookID string)
}

type Diagnostic struct {
	Hook    string
	Event   Event
	Message string
}

type Result struct {
	// Decision is the strictest hook opinion; DecisionNone when no hook spoke.
	Decision Decision
	Reason   string
	// Args is the rewritten tool arguments, nil when unchanged.
	Args json.RawMessage
	// Context is the appended text, capped.
	Context  string
	Continue bool
	// Diagnostics explains failures and ignored hooks.
	Diagnostics []Diagnostic
	// AllowByUser reports that a user-level hook allowed the call.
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

// Add registers a hook; duplicate IDs are rejected.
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

// Disabled reports whether a hook was disabled after repeated failures.
func (s *Set) Disabled(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.disabled[id]
}

// For returns the hooks that run for event, in order: user, workspace, plugin;
// by ID within a source. An untrusted workspace contributes nothing.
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
			return res // deny short-circuits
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
		// A user hook's Allow is a relaxation the caller may act on; Ask and
		// Deny from any hook still win.
		res.Decision = DecisionAllow
	}
	if res.Decision == DecisionAllow && !res.AllowByUser {
		// Only user hooks may speak allow; a plugin or workspace allow is an
		// opinion, not a relaxation.
		res.Decision = DecisionNone
	}
	return res
}

// StopRun runs Stop hooks and enforces the three-continuation limit per turn.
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

// recordFailure counts consecutive failures and disables a hook after the
// limit. The callback fires once, on the transition, never on every failure.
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
