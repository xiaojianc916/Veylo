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

	"veylo/internal/agent/core"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tasks"
	"veylo/internal/contract"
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

func (e Effects) Has(want Effects) bool { return e&want == want }

func (e Effects) Exceeds(limit Effects) bool { return e & ^limit != 0 }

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
	TargetCommand
	TargetHost
	// TargetResource is an opaque resource such as an MCP server or a skill.
	TargetResource
)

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

// Target is one structured thing a tool plans to touch. Rules match targets
// rather than raw argument strings, so a rule for "git status" cannot approve
// "rm -rf ~ ; git status".
type Target struct {
	Kind  TargetKind
	Value string
	Argv  []string
	// Dynamic marks a target the tool could not determine statically; rules may
	// never turn one into Allow.
	Dynamic bool
	// ReadOnly marks a command target that provably only reads, which lets Plan
	// mode allow it.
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

func (t TrackingLevel) String() string {
	switch t {
	case TrackingExact:
		return "exact"
	case TrackingSnapshot:
		return "snapshot"
	}
	return "none"
}

type Tracking struct {
	Level TrackingLevel
	// Paths are the files an Exact tracking call will change.
	Paths []string
}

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
	// Untrusted marks a tool whose output is evidence, not instructions: file
	// contents, commands, the web, MCP servers, plugins and subagent reports.
	// Their results are framed as untrusted data in the model context.
	Untrusted bool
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

type Call struct {
	ID   core.CallID
	Name string // model-facing name, frozen for the turn
	Args json.RawMessage
}

type Result struct {
	Content   []core.Part
	Display   json.RawMessage
	Artifacts []core.ArtifactRef
	IsError   bool
	// Useless marks a successful result that taught nothing (a search with no
	// matches, a wait that saw no progress). Compaction may elide it early; it
	// is never set together with IsError.
	Useless bool
	// Note is harness-owned text shown to the model after the result (for
	// example, where an oversized output was saved). It is not part of the
	// tool's content, so it stays outside an untrusted-data frame.
	Note string
	// Activated lists tools this call made callable (tool_search). The executor
	// records them as tools.activated.
	Activated []ID
}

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
	// OutputSchema, when set, asks the child's final report to be a JSON value
	// matching it.
	OutputSchema json.RawMessage
}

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

type Env struct {
	Session       core.SessionID
	Workspace     contract.WorkspaceID
	WorkspaceRoot string
	// MemoryDir is the user-level memory root (<data>/memory). Project memory
	// lives under the workspace's .veylo/memory.
	MemoryDir string
	// Skills loads skill bodies for the skill tool; nil disables it.
	Skills   SkillLoader
	Interact core.Interactor
	// ReadStates tracks read-before-edit and external modifications.
	ReadStates interface {
		MarkRead(path string, hash string)
		WasModified(path string) bool
	}
	Spawner Spawner
	// Tools searches the deferred part of this turn's tool set, so the model
	// can load a tool's schema on demand instead of seeing every schema up
	// front. Nil hides tool search.
	Tools ToolSearch
	// Shell runs a child process through the host's process supervisor, which
	// owns the process tree, the non-interactive environment, credential
	// stripping and Windows output decoding. Nil falls back to os/exec, which
	// the builtin uses only in tests.
	Shell ShellRunner
	// Blobs stores media a tool returns (an image Read, a tool result
	// attachment) so the event log keeps a reference, not the bytes. Nil
	// disables media results.
	Blobs store.BlobStore
	// Artifacts resolves a local:// reference to the file that backs it. Read
	// and grep use it, so the model pages through stored output by reference
	// instead of by a path that may not exist next session. Nil makes a
	// reference unreadable.
	Artifacts Artifacts
	// Tasks is the registry for background shell commands and subagents.
	// Bash, TaskOutput and TaskStop share it, so a task started in one tool
	// can be inspected or stopped through another.
	Tasks *tasks.Registry
	// Todos returns the session's current task list for TodoRead. Nil makes
	// TodoRead report that no list is available.
	Todos func() []core.TodoItem
	// CurrentMode and SetMode let the plan-mode tools switch the session's
	// permission posture. Nil disables them.
	CurrentMode func() string
	SetMode     func(mode string) error
}

// ShellResult is one child process's outcome.
type ShellResult struct {
	Stdout    string
	Stderr    string
	Code      int
	Truncated bool
}

// ShellRunner starts a program and waits for it.
type ShellRunner interface {
	Run(ctx context.Context, path string, args []string, dir string, env map[string]string, timeout time.Duration) (ShellResult, error)
}

// DeferredTool is what tool_search returns: enough to decide and to call.
type DeferredTool struct {
	Model       string          `json:"name"`
	Canonical   ID              `json:"canonical"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
}

// ToolSearch is implemented by the resolved tool set.
type ToolSearch interface {
	Search(query string, limit int) []DeferredTool
}

// Artifacts resolves a reference the harness wrote for this session (an
// oversized tool result, or evidence a compaction method moved out of the
// context) to the file that backs it. A nil port makes references unreadable:
// the model then only sees the inline preview, never a dangling path.
type Artifacts interface {
	Locate(session core.SessionID, ref string) (path string, ok bool)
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

func (f Func) Spec() Spec { return f.S }

func (f Func) Plan(ctx context.Context, env Env, args json.RawMessage) (Plan, error) {
	if f.PlanFn == nil {
		return Plan{}, nil
	}
	return f.PlanFn(ctx, env, args)
}

func (f Func) Run(ctx context.Context, env Env, call Call, plan Plan) (Result, error) {
	return f.RunFn(ctx, env, call, plan)
}

func TextResult(text string) Result {
	return Result{Content: []core.Part{{Kind: core.PartText, Text: text}}}
}

func ErrorResult(message string) Result {
	return Result{
		Content: []core.Part{{Kind: core.PartText, Text: message}},
		IsError: true,
	}
}
