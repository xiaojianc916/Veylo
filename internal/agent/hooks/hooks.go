// Package hooks implements ZCode's lifecycle hook surface: PreToolUse,
// PostToolUse, PostToolUseFailure, UserPromptSubmit, Stop, SubagentStart/Stop,
// PreCompact/PostCompact, PermissionRequest, and SessionStart/End.
//
// Hooks are extension points, not policy. A PreToolUse hook may deny or rewrite
// an input; Post hooks only observe. Workspace hooks must be trusted before
// they run.
package hooks

import (
	"context"
	"time"

	"poietica/internal/domain"
)

// Event is one hook point.
type Event string

const (
	PreToolUse         Event = "PreToolUse"
	PostToolUse        Event = "PostToolUse"
	PostToolUseFailure Event = "PostToolUseFailure"
	UserPromptSubmit   Event = "UserPromptSubmit"
	Stop               Event = "Stop"
	SubagentStart      Event = "SubagentStart"
	SubagentStop       Event = "SubagentStop"
	PreCompact         Event = "PreCompact"
	PostCompact        Event = "PostCompact"
	PermissionRequest  Event = "PermissionRequest"
	SessionStart       Event = "SessionStart"
	SessionEnd         Event = "SessionEnd"
)

// Decision is a hook's answer.
type Decision string

const (
	DecisionNone  Decision = ""
	DecisionAllow Decision = "allow"
	DecisionDeny  Decision = "deny"
)

// Input is the data a hook receives.
type Input struct {
	Event      Event          `json:"event"`
	SessionID  string         `json:"session_id"`
	TurnID     string         `json:"turn_id,omitempty"`
	TraceID    string         `json:"trace_id,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	ToolName   string         `json:"tool_name,omitempty"`
	Arguments  string         `json:"arguments,omitempty"`
	Result     string         `json:"result,omitempty"`
	Error      string         `json:"error,omitempty"`
	Safety     domain.Safety  `json:"safety,omitempty"`
	Source     string         `json:"source,omitempty"`
	Payload    map[string]any `json:"payload,omitempty"`
}

// Result is a hook's output. AdditionalContext is appended to the model-visible
// context; ModifiedInput replaces the tool input for PreToolUse.
type Result struct {
	Decision          Decision `json:"decision,omitempty"`
	Reason            string   `json:"reason,omitempty"`
	AdditionalContext string   `json:"additional_context,omitempty"`
	ModifiedInput     string   `json:"modified_input,omitempty"`
	SystemMessage     string   `json:"system_message,omitempty"`
	DurationMS        int64    `json:"duration_ms,omitempty"`
	Source            string   `json:"source,omitempty"`
}

// Hook is one registered callback.
type Hook interface {
	Event() Event
	Run(ctx context.Context, in Input) (Result, error)
}

// FuncHook adapts a function to Hook.
type FuncHook struct {
	On    Event
	Fn    func(context.Context, Input) (Result, error)
	Label string
}

// Event implements Hook.
func (h FuncHook) Event() Event { return h.On }

// Run implements Hook.
func (h FuncHook) Run(ctx context.Context, in Input) (Result, error) {
	if h.Fn == nil {
		return Result{}, nil
	}
	return h.Fn(ctx, in)
}

// Runner executes hooks in registration order with a per-hook timeout.
type Runner struct {
	hooks   map[Event][]Hook
	timeout time.Duration
}

// NewRunner returns an empty runner with a 10s default timeout.
func NewRunner() *Runner {
	return &Runner{hooks: map[Event][]Hook{}, timeout: 10 * time.Second}
}

// SetTimeout changes the per-hook timeout.
func (r *Runner) SetTimeout(d time.Duration) {
	if d > 0 {
		r.timeout = d
	}
}

// Add registers a hook.
func (r *Runner) Add(h Hook) {
	if h == nil || h.Event() == "" {
		return
	}
	r.hooks[h.Event()] = append(r.hooks[h.Event()], h)
}

// Set replaces every hook of a given event.
func (r *Runner) Set(event Event, hooks ...Hook) {
	r.hooks[event] = append([]Hook(nil), hooks...)
}

// Clear removes every hook.
func (r *Runner) Clear() { r.hooks = map[Event][]Hook{} }

// Run executes the hooks for in.Event. A deny stops the chain. Hook errors are
// reported as a deny for PreToolUse (fail closed) and ignored otherwise.
func (r *Runner) Run(ctx context.Context, in Input) Result {
	list := r.hooks[in.Event]
	if len(list) == 0 {
		return Result{Decision: DecisionNone}
	}
	var combined Result
	for _, h := range list {
		start := time.Now()
		hctx, cancel := context.WithTimeout(ctx, r.timeout)
		res, err := h.Run(hctx, in)
		cancel()
		res.DurationMS = time.Since(start).Milliseconds()
		if res.Source == "" {
			res.Source = "hook"
		}
		if err != nil {
			if in.Event == PreToolUse || in.Event == PermissionRequest {
				return Result{Decision: DecisionDeny, Reason: "hook failed: " + err.Error(), Source: res.Source}
			}
			continue
		}
		if res.AdditionalContext != "" {
			if combined.AdditionalContext != "" {
				combined.AdditionalContext += "\n"
			}
			combined.AdditionalContext += res.AdditionalContext
		}
		if res.SystemMessage != "" {
			combined.SystemMessage = res.SystemMessage
		}
		if res.ModifiedInput != "" {
			combined.ModifiedInput = res.ModifiedInput
		}
		if res.Decision == DecisionDeny {
			combined.Decision = DecisionDeny
			combined.Reason = res.Reason
			combined.Source = res.Source
			return combined
		}
		if res.Decision == DecisionAllow && combined.Decision == DecisionNone {
			combined.Decision = DecisionAllow
			combined.Reason = res.Reason
			combined.Source = res.Source
		}
	}
	return combined
}

// Has reports whether any hook is registered for event.
func (r *Runner) Has(event Event) bool { return len(r.hooks[event]) > 0 }
