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

type ID string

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

type TargetKind uint8

const (
	TargetPath TargetKind = iota
	TargetCommand
	TargetHost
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
	Dynamic  bool
	ReadOnly bool
}

type AccessMode uint8

const (
	AccessRead AccessMode = iota
	AccessWrite
)

type Access struct {
	Key       string
	Mode      AccessMode
	Exclusive bool
}

type TrackingLevel uint8

const (
	TrackingNone TrackingLevel = iota
	TrackingExact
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
	Paths []string
}

type Spec struct {
	ID          ID
	Title       string
	Description string
	Schema      json.RawMessage
	MaxEffects  Effects
	Timeout     time.Duration
	MaxOutput   int
	Deferred    bool
	Untrusted   bool
}

type Plan struct {
	Effects  Effects
	Targets  []Target
	Access   []Access
	Tracking Tracking
	Dialect  string
	Preview  json.RawMessage
}

type Call struct {
	ID   core.CallID
	Name string
	Args json.RawMessage
}

type Result struct {
	Content   []core.Part
	Display   json.RawMessage
	Artifacts []core.ArtifactRef
	IsError   bool
	Useless   bool
	Note      string
	Activated []ID
}

type ChildSpec struct {
	Agent        string
	Parent       core.SessionID
	Call         core.CallID
	Prompt       string
	Workspace    string
	Tools        []ID
	Mode         string
	MaxSteps     int
	Background   bool
	OutputSchema json.RawMessage
}

type Child interface {
	Session() core.SessionID
	Wait(ctx context.Context) (Result, error)
}

type Spawner interface {
	Spawn(ctx context.Context, spec ChildSpec) (Child, error)
}

type SkillLoader interface {
	LoadSkill(workspace, name string) (string, bool)
}

type Env struct {
	Session       core.SessionID
	Workspace     contract.WorkspaceID
	WorkspaceRoot string
	MemoryDir     string
	Skills        SkillLoader
	Interact      core.Interactor
	ReadStates    interface {
		MarkRead(path string, hash string)
		WasModified(path string) bool
	}
	Spawner     Spawner
	Tools       ToolSearch
	Shell       ShellRunner
	Blobs       store.BlobStore
	Artifacts   Artifacts
	Tasks       *tasks.Registry
	Todos       func() []core.TodoItem
	CurrentMode func() string
	SetMode     func(mode string) error
}

type ShellResult struct {
	Stdout    string
	Stderr    string
	Code      int
	Truncated bool
}

type ShellRunner interface {
	Run(ctx context.Context, path string, args []string, dir string, env map[string]string, timeout time.Duration) (ShellResult, error)
}

type DeferredTool struct {
	Model       string          `json:"name"`
	Canonical   ID              `json:"canonical"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
}

type ToolSearch interface {
	Search(query string, limit int) []DeferredTool
}

type Artifacts interface {
	Locate(session core.SessionID, ref string) (path string, ok bool)
}

type Tool interface {
	Spec() Spec
	Plan(ctx context.Context, env Env, args json.RawMessage) (Plan, error)
	Run(ctx context.Context, env Env, call Call, plan Plan) (Result, error)
}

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
