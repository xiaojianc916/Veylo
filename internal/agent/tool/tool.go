// Package tool defines what a tool is and how the rest of the agent sees it:
// a Spec for the model, a Plan that declares side effects before anything
// happens, and a Run that is only called after approval.
//
// The Plan is the contract that makes permission checks, parallel scheduling
// and rollback possible: the tool itself states its effects, targets, access
// keys and tracking level before execution, and the pipeline trusts only what
// it can verify.
package tool

import (
	"context"
	"encoding/json"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/contract"
)

// ID is the canonical tool identifier: <source>/<namespace>/<name>, such as
// builtin/fs/edit or mcp/github/search_issues. It is stable across turns and
// stored in the event log; the model-facing name is derived from it.
type ID string

// Effects is a capability set. A tool's Spec declares the maximum it may ever
// claim; Plan must stay within it.
type Effects uint16

const (
	EffectRead Effects = 1 << iota
	EffectWrite
	EffectExec
	EffectNetwork
	EffectExternal
	EffectOutside
	EffectDestructive
)

// Has reports whether e contains want.
func (e Effects) Has(want Effects) bool { return e&want == want }

// Exceeds reports whether e claims something beyond limit.
func (e Effects) Exceeds(limit Effects) bool { return e & ^limit != 0 }

// String renders the set for logs and approval cards.
func (e Effects) String() string {
	names := []struct {
		f    Effects
		name string
	}{
		{EffectRead, "read"}, {EffectWrite, "write"}, {EffectExec, "exec"},
		{EffectNetwork, "network"}, {EffectExternal, "external"},
		{EffectOutside, "outside"}, {EffectDestructive, "destructive"},
	}
	out := ""
	for _, n := range names {
		if e.Has(n.f) {
			if out != "" {
				out += "+"
			}
			out += n.name
		}
	}
	if out == "" {
		return "none"
	}
	return out
}

// TargetKind is the sort of thing a rule can match.
type TargetKind uint8

const (
	// TargetPath is a filesystem path, normalized relative to the workspace.
	TargetPath TargetKind = iota
	// TargetCommand is one simple command with its argv.
	TargetCommand
	// TargetHost is a network host.
	TargetHost
	// TargetResource is an opaque resource such as an MCP server or a skill.
	TargetResource
)

// String names the kind.
func (k TargetKind) String() string {
	switch k {
	case TargetPath:
		return "path"
	case TargetCommand:
		return "command"
	case TargetHost:
		return "host"
	}
	return "resource"
}

// Target is one structured thing a tool plans to touch. Rules match Targets,
// never raw argument strings, which is what stops a rule for "git status" from
// approving "rm -rf ~ ; git status".
type Target struct {
	Kind  TargetKind
	Value string
	Argv  []string // for TargetCommand
	// Dynamic marks a target the tool could not determine statically. Rules
	// may never turn a dynamic target into Allow.
	Dynamic bool
	// ReadOnly marks a command target that provably only reads, which lets
	// Plan mode allow it.
	ReadOnly bool
}

// AccessMode is how a scheduled call uses a shared resource.
type AccessMode uint8

const (
	AccessRead AccessMode = iota
	AccessWrite
)

// Access declares one resource a call touches, so the executor can run
// non-conflicting calls in parallel. Calls that share a Key conflict when at
// least one is a write, or when either is Exclusive.
type Access struct {
	Key       string
	Mode      AccessMode
	Exclusive bool
}

// TrackingLevel says how much rollback a call supports.
type TrackingLevel uint8

const (
	// TrackingNone has no rollback, as with network requests.
	TrackingNone TrackingLevel = iota
	// TrackingExact restores byte-for-byte from pre-images.
	TrackingExact
	// TrackingSnapshot restores best-effort from a shadow repository.
	TrackingSnapshot
)

// String names the level.
func (t TrackingLevel) String() string {
	switch t {
	case TrackingExact:
		return "exact"
	case TrackingSnapshot:
		return "snapshot"
	}
	return "none"
}

// Tracking is the rollback plan for a call.
type Tracking struct {
	Level TrackingLevel
	// Paths are the files an Exact tracking call will change.
	Paths []string
}

// Spec is the static description of a tool.
type Spec struct {
	ID          ID
	Title       string
	Description string
	Schema      json.RawMessage
	// MaxEffects is the static ceiling on Plan.Effects.
	MaxEffects Effects
	Timeout    time.Duration
	MaxOutput  int
	// Deferred tools are listed by name only until the model searches for them.
	Deferred bool
}

// Plan is what a tool intends to do, declared before it does anything. It has
// no side effects; the preparation phase calls Plan serially.
type Plan struct {
	Effects  Effects
	Targets  []Target
	Access   []Access
	Tracking Tracking
	// Dialect names the shell dialect a command plan was parsed with, so rules
	// do not cross dialects.
	Dialect string
	// Preview is what an approval card shows, such as a diff.
	Preview json.RawMessage
}

// Call is one model-requested invocation.
type Call struct {
	ID   core.CallID
	Name string // model-facing name, frozen for the turn
	Args json.RawMessage
}

// Result is what the model and the UI receive.
type Result struct {
	Content   []core.Part
	Display   json.RawMessage
	Artifacts []core.ArtifactRef
	IsError   bool
}

// ChildSpec describes a sub-session a tool asks for.
type ChildSpec struct {
	Agent string
	// Parent is the session that asked for the child, for spawned/finished
	// events and background reminders. Call is the task tool call, so parent
	// recovery can attach the child's partial report.
	Parent core.SessionID
	Call   core.CallID
	Prompt string
	// Workspace is the parent's workspace root, which scopes the child's
	// prompt sources and file boundaries.
	Workspace  string
	Tools      []ID
	Mode       string
	MaxSteps   int
	Background bool
}

// Child is a spawned sub-session.
type Child interface {
	Session() core.SessionID
	// Wait returns the child's final report.
	Wait(ctx context.Context) (Result, error)
}

// Spawner creates sub-sessions for the task tool. session implements it and
// passes it in Env at call time, which keeps the dependency pointing down.
type Spawner interface {
	Spawn(ctx context.Context, spec ChildSpec) (Child, error)
}

// SkillLoader returns a skill's instructions by name for a workspace. The
// catalog itself is a prompt source; this port loads the body on demand, which
// is the progressive-disclosure half of the skill design.
type SkillLoader interface {
	LoadSkill(workspace, name string) (string, bool)
}

// Env is the per-call environment the pipeline passes to Plan and Run.
type Env struct {
	// Session is the session the call runs in.
	Session       core.SessionID
	Workspace     contract.WorkspaceID
	WorkspaceRoot string
	// MemoryDir is the user-level memory root (<data>/memory). Project memory
	// lives under the workspace's .poietica/memory.
	MemoryDir string
	// Skills loads skill bodies for the skill tool; nil disables it.
	Skills SkillLoader
	// Interact asks the user questions from ask_user.
	Interact core.Interactor
	// ReadStates tracks read-before-edit and external modifications.
	ReadStates interface {
		MarkRead(path string, hash string)
		WasModified(path string) bool
	}
	Spawner Spawner
}

// Tool is what every source implements: builtin, plugin, MCP and the task
// tool alike.
type Tool interface {
	Spec() Spec
	Plan(ctx context.Context, env Env, args json.RawMessage) (Plan, error)
	Run(ctx context.Context, env Env, call Call, plan Plan) (Result, error)
}

// Func is a tool built from functions, for tests and small builtins.
type Func struct {
	S      Spec
	PlanFn func(ctx context.Context, env Env, args json.RawMessage) (Plan, error)
	RunFn  func(ctx context.Context, env Env, call Call, plan Plan) (Result, error)
}

// Spec implements Tool.
func (f Func) Spec() Spec { return f.S }

// Plan implements Tool.
func (f Func) Plan(ctx context.Context, env Env, args json.RawMessage) (Plan, error) {
	if f.PlanFn == nil {
		return Plan{}, nil
	}
	return f.PlanFn(ctx, env, args)
}

// Run implements Tool.
func (f Func) Run(ctx context.Context, env Env, call Call, plan Plan) (Result, error) {
	return f.RunFn(ctx, env, call, plan)
}

// TextResult builds a result carrying one text part.
func TextResult(text string) Result {
	return Result{Content: []core.Part{{Kind: core.PartText, Text: text}}}
}

// ErrorResult builds a model-visible error result.
func ErrorResult(message string) Result {
	return Result{
		Content: []core.Part{{Kind: core.PartText, Text: message}},
		IsError: true,
	}
}
