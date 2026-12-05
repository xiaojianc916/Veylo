package agent

import (
	"context"

	"poietica/internal/agent/core"
	"poietica/internal/agent/exec"
	"poietica/internal/agent/hook"
	"poietica/internal/agent/llm"
	"poietica/internal/agent/loop"
	"poietica/internal/agent/policy"
	"poietica/internal/agent/prompt"
	"poietica/internal/agent/session"
	"poietica/internal/agent/store"
	"poietica/internal/agent/tool"
	"poietica/internal/kit/errs"
)

// Config is the fixed part of a runtime: which model to use, the prompt's
// system half, and the workspace boundaries.
type Config struct {
	Provider llm.Provider
	Model    llm.ModelInfo
	System   string
	Static   []string
	Skills   prompt.SkillSource
	Bounds   policy.Boundaries
	MaxSteps int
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
	set := tool.Resolve(registry, nil, nil)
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
		Skills:    r.cfg.Skills,
		Summarize: r.deps.Summarize, MaxSteps: r.cfg.MaxSteps,
	})
	actor, err := session.NewActor(ctx, session.ActorDeps{
		Log: r.deps.Log, Snapshots: r.deps.Snapshots, Drafts: r.deps.Drafts, Runner: runner,
	}, id)
	if err != nil {
		return nil, err
	}
	holder.actor = actor
	return actor, nil
}

// actorHolder lets the event callback reach the actor that is created after
// the executor.
type actorHolder struct{ actor *session.Actor }
