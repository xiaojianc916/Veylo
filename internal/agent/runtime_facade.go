package agent

import (
	"context"
	"fmt"

	"veylo/internal/agent/core"
	"veylo/internal/agent/exec"
	"veylo/internal/agent/hook"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/loop"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/session"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tool"
	"veylo/internal/kit/errs"
)

// Config is the fixed part of a runtime: which model to use, the prompt's
// system half, and the workspace boundaries.
type Config struct {
	Provider llm.Provider
	Model    llm.ModelInfo
	System   string
	Static   []string
	Skills   prompt.SkillSource
	Source   prompt.StaticSource
	Bounds   policy.Boundaries
	MaxSteps int
	// Reasoning returns the effort for each model call, so a session picks up
	// a level changed from the composer without reopening. nil sends none.
	Reasoning func() string
	// AllowTools and DenyTools filter the registry for this session. Child
	// sessions use them to apply a subagent definition's tool list.
	AllowTools []tool.ID
	DenyTools  []tool.ID
}

// Deps are the ports the runtime needs. features/conversation provides the
// event log, snapshots and drafts; the composition root provides the rest.
type Deps struct {
	Log       store.EventLog
	Snapshots store.SnapshotStore
	Drafts    store.DraftStore
	Blobs     store.BlobStore
	Tools     *tool.Registry
	Interact  core.Interactor
	Hooks     *hook.Set
	Rules     policy.RuleStore
	// Skills loads skill bodies for the skill tool; MemoryDir is the user
	// memory root for the memory tool.
	Skills    tool.SkillLoader
	MemoryDir string
	// Spawner creates child sessions for the task tool; nil disables
	// subagents.
	Spawner tool.Spawner
	// Diagnostic receives model/tool compatibility notices, such as a tool
	// whose schema the model's dialect cannot express.
	Diagnostic func(message string)
	// Summarize compacts history when the context budget runs out.
	Summarize func(ctx context.Context, old []core.Message) (string, error)
}

// Runtime is the public agent facade. It assembles one session actor per
// session and hides the loop, executor and ports behind the actor API.
type Runtime struct {
	cfg  Config
	deps Deps
}

// NewRuntime returns a runtime. It does not touch the disk; Open does the
// recovery work a session needs.
func NewRuntime(cfg Config, deps Deps) *Runtime {
	return &Runtime{cfg: cfg, deps: deps}
}

// Open opens a session, running crash recovery when the log ends mid-turn.
func (r *Runtime) Open(ctx context.Context, id core.SessionID) (*session.Actor, error) {
	if r.cfg.Provider == nil {
		return nil, errs.Newf(errs.ErrInvalid, "runtime has no model provider")
	}
	if r.deps.Log == nil {
		return nil, errs.Newf(errs.ErrInvalid, "runtime has no event log")
	}
	// The executor emits events through the actor, and the actor needs the
	// runner that owns the executor. A holder breaks that cycle without a
	// global: the actor exists before the first turn can run.
	holder := &actorHolder{}
	registry := r.deps.Tools
	if registry == nil {
		registry = tool.NewRegistry()
	}
	set := r.filterTools(tool.Resolve(registry, r.cfg.AllowTools, r.cfg.DenyTools))
	wiring := exec.Deps{
		Hooks: r.deps.Hooks, Interactor: r.deps.Interact, Rules: r.deps.Rules,
		Blobs: r.deps.Blobs,
		Emit: func(ctx context.Context, events []core.SessionEvent) error {
			if holder.actor == nil {
				return nil
			}
			return holder.actor.Append(ctx, events...)
		},
	}
	runner := loop.New(loop.Deps{
		Provider: r.cfg.Provider, Model: r.cfg.Model, ToolSet: set,
		Exec: exec.New(wiring), Hooks: r.deps.Hooks, Rules: r.deps.Rules,
		Bounds: r.cfg.Bounds, System: r.cfg.System, Static: r.cfg.Static,
		Skills:      r.cfg.Skills,
		Source:      r.cfg.Source,
		SkillLoader: r.deps.Skills,
		MemoryDir:   r.deps.MemoryDir,
		Spawner:     r.deps.Spawner,
		Interact:    r.deps.Interact,
		Summarize:   r.deps.Summarize, MaxSteps: r.cfg.MaxSteps,
		Reasoning: r.cfg.Reasoning,
	})
	actor, err := session.NewActor(ctx, session.ActorDeps{
		Log: r.deps.Log, Snapshots: r.deps.Snapshots, Drafts: r.deps.Drafts, Runner: runner,
		Model: r.cfg.Model.ID, Toolset: set.Digest(),
	}, id)
	if err != nil {
		return nil, err
	}
	holder.actor = actor
	return actor, nil
}

// filterTools drops tools whose schema the model's dialect cannot express and
// stores the converted schema for the rest. The model never sees a tool it
// would reject, and the omission is reported instead of being silent.
func (r *Runtime) filterTools(set *tool.ToolSet) *tool.ToolSet {
	dialect := r.cfg.Model.Caps.SchemaDialect
	if dialect == "" {
		return set
	}
	kept := make([]tool.Entry, 0, len(set.Entries))
	for _, entry := range set.Entries {
		converted, err := llm.ConvertSchema(dialect, entry.Spec.Schema)
		if err != nil {
			if r.deps.Diagnostic != nil {
				r.deps.Diagnostic(fmt.Sprintf("tool %s is unavailable for %s: %v", entry.Canonical, r.cfg.Model.ID, err))
			}
			continue
		}
		entry.Spec.Schema = converted
		kept = append(kept, entry)
	}
	return tool.NewToolSet(kept)
}

// actorHolder lets the event callback reach the actor that is created after
// the executor.
type actorHolder struct{ actor *session.Actor }
