package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Runner executes an external command hook: it writes stdin and returns stdout,
// the exit code and a transport error. The agent package cannot start processes
// itself (it must stay a pure library), so the composition root supplies a
// base/proc-backed runner.
type Runner func(ctx context.Context, argv []string, stdin []byte, timeout time.Duration) (stdout []byte, code int, err error)

// CommandHook is a hook configured by the user or the workspace: an executable
// that reads one JSON request on stdin and writes one JSON response on stdout.
// It is the second form of hook next to plugin hooks.
type CommandHook struct {
	HookID     string
	HookSource Source
	HookEvents []Event
	// Block makes a failure deny instead of ask. Only user hooks may set it.
	Block bool
	// Argv is the executable and its arguments.
	Argv []string
	// Limit overrides the set's per-hook timeout, capped at one minute.
	Limit time.Duration
	Run   Runner
}

func (h CommandHook) ID() string { return h.HookID }

func (h CommandHook) Source() Source { return h.HookSource }

func (h CommandHook) Events() []Event { return h.HookEvents }

func (h CommandHook) FailureBlock() bool { return h.Block }

// TimeoutOverride is read by Set.Run for per-hook timeouts. The plan caps a
// configured timeout at 60s.
func (h CommandHook) TimeoutOverride() time.Duration {
	if h.Limit <= 0 {
		return 0
	}
	if h.Limit > time.Minute {
		return time.Minute
	}
	return h.Limit
}

// commandInput is the JSON a hook executable reads. It deliberately carries
// only the documented fields; host internals stay out of the extension surface.
type commandInput struct {
	Event   string          `json:"event"`
	Session string          `json:"session"`
	Turn    string          `json:"turn"`
	Tool    string          `json:"tool,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
	Prompt  string          `json:"prompt,omitempty"`
	Result  string          `json:"result,omitempty"`
	IsError bool            `json:"is_error,omitempty"`
}

// commandOutput is the JSON a hook executable writes. Unknown fields are
// ignored, so a hook written for a newer minor version still works.
type commandOutput struct {
	Decision string          `json:"decision,omitempty"`
	Reason   string          `json:"reason,omitempty"`
	Args     json.RawMessage `json:"args,omitempty"`
	Context  string          `json:"context,omitempty"`
	Continue bool            `json:"continue,omitempty"`
}

func (h CommandHook) Invoke(ctx context.Context, in Input) (Output, error) {
	if h.Run == nil {
		return Output{}, fmt.Errorf("hook %s: no command runner", h.HookID)
	}
	req := commandInput{
		Event: string(in.Event), Session: string(in.Session), Turn: string(in.Turn),
		Tool: in.Tool, Args: in.Args, Prompt: in.Prompt, Result: in.Result, IsError: in.IsError,
	}
	stdin, err := json.Marshal(req)
	if err != nil {
		return Output{}, fmt.Errorf("hook %s: encode input: %w", h.HookID, err)
	}
	stdout, code, err := h.Run(ctx, h.Argv, stdin, h.TimeoutOverride())
	if err != nil {
		return Output{}, fmt.Errorf("hook %s: %w", h.HookID, err)
	}
	if code != 0 {
		return Output{}, fmt.Errorf("hook %s: exited with status %d", h.HookID, code)
	}
	// Empty output means "no opinion", which is a valid hook result.
	if len(stdout) == 0 {
		return Output{}, nil
	}
	var out commandOutput
	if err := json.Unmarshal(stdout, &out); err != nil {
		return Output{}, fmt.Errorf("hook %s: decode output: %w", h.HookID, err)
	}
	var res Output
	switch out.Decision {
	case "":
		res.Decision = DecisionNone
	case "allow":
		res.Decision = DecisionAllow
	case "ask":
		res.Decision = DecisionAsk
	case "deny":
		res.Decision = DecisionDeny
	default:
		return Output{}, fmt.Errorf("hook %s: unknown decision %q", h.HookID, out.Decision)
	}
	res.Reason = out.Reason
	res.Args = out.Args
	res.Context = out.Context
	res.Continue = out.Continue
	return res, nil
}

// CommandSpec is the persisted shape of a command hook. It is configuration,
// so it uses stable strings rather than the typed enums.
type CommandSpec struct {
	ID           string   `json:"id"`
	Events       []string `json:"events"`
	Command      []string `json:"command"`
	TimeoutMS    int      `json:"timeout_ms,omitempty"`
	FailureBlock bool     `json:"failure_block,omitempty"`
}

// NewCommandHook builds a hook from its spec. An empty or unknown event list
// is rejected by the caller, not silently ignored, so a typo is loud.
func NewCommandHook(id string, source Source, spec CommandSpec, run Runner) (CommandHook, error) {
	if id == "" {
		id = spec.ID
	}
	if id == "" || len(spec.Command) == 0 {
		return CommandHook{}, fmt.Errorf("hook: id and command are required")
	}
	var events []Event
	for _, name := range spec.Events {
		e := Event(name)
		switch e {
		case SessionStart, UserPromptSubmit, PreToolUse, PostToolUse, PreCompact, Stop:
			events = append(events, e)
		default:
			return CommandHook{}, fmt.Errorf("hook %s: unknown event %q", id, name)
		}
	}
	if len(events) == 0 {
		return CommandHook{}, fmt.Errorf("hook %s: no events", id)
	}
	var limit time.Duration
	if spec.TimeoutMS > 0 {
		limit = time.Duration(spec.TimeoutMS) * time.Millisecond
	}
	return CommandHook{
		HookID: id, HookSource: source, HookEvents: events,
		// Only a user hook may block on failure.
		Block: spec.FailureBlock && source == SourceUser,
		Argv:  spec.Command, Limit: limit, Run: run,
	}, nil
}
