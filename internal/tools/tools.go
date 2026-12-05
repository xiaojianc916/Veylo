// Package tools defines the agent's tool surface and its built-in,
// workspace-confined tools. Plugin-provided tools register into the same
// registry at runtime.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"poietica/internal/domain"
)

// Env is what a tool may know about the run it executes in.
type Env struct {
	// Workspace is the directory the user attached to the thread; tools may
	// not leave it.
	Workspace string
	// ThreadID and ProfileID identify the conversation and provider.
	ThreadID  string
	ProfileID string
	// RunID is the current turn, for usage records and hooks.
	RunID string
	// CallID identifies the tool call that is running, for sessions that need
	// a stable id (subagents).
	CallID string
	// Depth is 0 for the main agent and grows for subagents.
	Depth int
	// Mode is the collaboration posture the call runs under. Subagents use it
	// to derive their own permission mode.
	Mode domain.ApprovalMode
}

// Tool is one agent capability. The metadata mirrors ZCode's tool contract:
// what the tool may touch, whether it is read-only, and what counts as a
// destructive invocation. The permission service reads it, never the tool
// name.
type Tool struct {
	Name        string
	Description string
	// Parameters is a JSON Schema object describing the arguments.
	Parameters json.RawMessage
	Safety     domain.Safety

	// ReadOnly tools never change the machine. Plan mode allows only these.
	ReadOnly bool
	// ConcurrentSafe tools may run in parallel with other concurrent-safe
	// tools. Read-only tools default to true; writes and shells default to
	// false. The scheduler reads this, never the tool name.
	ConcurrentSafe bool
	// RequiresRead asks the executor to require a fresh read of the target
	// path before a write/edit. It is enforced only when the host enables
	// read-before-edit; the contract still records the intent.
	RequiresRead bool
	// Destructive marks a tool (or a particular invocation) as hard to undo.
	Destructive bool
	// DestructiveFunc refines Destructive from the arguments, as a shell
	// command is destructive only for some command lines.
	DestructiveFunc func(args json.RawMessage) bool
	// SideEffect is none, session, workspace, system or network.
	SideEffect string
	// Permission is the capability name: read, edit, shell, network, plugin.
	Permission string
	// Risk is low, medium, high or critical.
	Risk string
	// AlwaysAsk forces a prompt even in YOLO/Guarded modes.
	AlwaysAsk bool
	// MaxOutput bounds the result the model sees, in bytes; larger output is
	// written to an artifact file. Zero uses the executor default.
	MaxOutput int
	// Timeout overrides the executor's default timeout.
	Timeout time.Duration
	// Source is "builtin" or the plugin ID that registered the tool.
	Source string
	Run    func(ctx context.Context, args json.RawMessage, env Env) (string, error)
}

// IsDestructive reports whether this invocation is destructive.
func (t Tool) IsDestructive(args json.RawMessage) bool {
	if t.Destructive {
		return true
	}
	if t.DestructiveFunc != nil {
		return t.DestructiveFunc(args)
	}
	return false
}

// SideEffects reports whether the tool has side effects at all.
func (t Tool) SideEffects() bool { return !t.ReadOnly || t.SideEffect != "" && t.SideEffect != "none" }

// Registry holds the current tool set. It is safe for concurrent use because
// plugins can add and remove tools while a run is reading them.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

// NewRegistry returns a registry with the given tools.
func NewRegistry(initial ...Tool) *Registry {
	r := &Registry{tools: map[string]Tool{}}
	for _, t := range initial {
		r.Add(t)
	}
	return r
}

// Add registers or replaces a tool.
func (r *Registry) Add(t Tool) {
	if t.Name == "" || t.Run == nil {
		return
	}
	if t.Safety == "" {
		t.Safety = domain.SafetyWrite
	}
	if t.ReadOnly {
		t.ConcurrentSafe = true
	}
	if t.Source == "" {
		t.Source = "builtin"
	}
	if t.SideEffect == "" {
		if t.ReadOnly {
			t.SideEffect = "none"
		} else {
			t.SideEffect = "workspace"
		}
	}
	if t.Permission == "" {
		switch {
		case t.ReadOnly:
			t.Permission = "read"
		case t.Safety == domain.SafetyShell:
			t.Permission = "shell"
		default:
			t.Permission = "edit"
		}
	}
	if t.Risk == "" {
		switch t.Safety {
		case domain.SafetyRead:
			t.Risk = "low"
		case domain.SafetyShell:
			t.Risk = "high"
		default:
			t.Risk = "medium"
		}
	}
	r.mu.Lock()
	r.tools[t.Name] = t
	r.mu.Unlock()
}

// Remove deletes a tool by name.
func (r *Registry) Remove(name string) {
	r.mu.Lock()
	delete(r.tools, name)
	r.mu.Unlock()
}

// RemoveSource deletes every tool registered by source.
func (r *Registry) RemoveSource(source string) {
	r.mu.Lock()
	for name, t := range r.tools {
		if t.Source == source {
			delete(r.tools, name)
		}
	}
	r.mu.Unlock()
}

// Get returns a tool by name.
func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	t, ok := r.tools[name]
	r.mu.RUnlock()
	return t, ok
}

// List returns the tools sorted by name.
func (r *Registry) List() []Tool {
	r.mu.RLock()
	out := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Execute runs a tool. It returns an error for an unknown tool and for a
// tool whose handler fails.
func (r *Registry) Execute(ctx context.Context, name string, args json.RawMessage, env Env) (string, error) {
	t, ok := r.Get(name)
	if !ok {
		return "", fmt.Errorf("unknown tool %q", name)
	}
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	if !json.Valid(args) {
		return "", fmt.Errorf("tool %q: arguments are not valid JSON", name)
	}
	result, err := t.Run(ctx, args, env)
	if err != nil {
		return result, err
	}
	return result, nil
}

// ParamSchema builds a JSON Schema object from properties and required names.
func ParamSchema(properties map[string]any, required ...string) json.RawMessage {
	if properties == nil {
		properties = map[string]any{}
	}
	m := map[string]any{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		m["required"] = required
	}
	m["additionalProperties"] = false
	raw, _ := json.Marshal(m)
	return raw
}

// Prop builds one property schema.
func Prop(typ, description string) map[string]any {
	return map[string]any{"type": typ, "description": description}
}
