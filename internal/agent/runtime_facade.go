package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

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
	// MicroThreshold and SummaryThreshold are the compaction fractions; zero
	// uses the prompt defaults (0.70 / 0.85).
	MicroThreshold   float64
	SummaryThreshold float64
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
	// Changes records pre-images and snapshots and verifies read-before-write.
	Changes exec.Tracker
	// Rewinder restores a turn's files for session.Rewind. Nil disables it.
	Rewinder session.Rewinder
	// Shell runs the shell tool through the host's process supervisor.
	Shell tool.ShellRunner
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
	// Logf receives session diagnostics (unknown events, skipped payloads).
	Logf func(format string, args ...any)
	// Summarize compacts history when the context budget runs out.
	Summarize func(ctx context.Context, old []core.Message) (string, error)
}

// Runtime is the public agent facade. It assembles one session actor per
// session and hides the loop, executor and ports behind the actor API.
type Runtime struct {
	cfg  Config
	deps Deps
	// reported deduplicates tool-compatibility notices, which are produced
	// once per turn now that the tool set is re-resolved.
	reportedMu sync.Mutex
	reported   map[string]bool
}

// NewRuntime returns a runtime without touching the disk; Open does the
// recovery work a session needs.
func NewRuntime(cfg Config, deps Deps) *Runtime {
	return &Runtime{cfg: cfg, deps: deps, reported: map[string]bool{}}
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
		Changes: r.deps.Changes, Blobs: r.deps.Blobs,
		Emit: func(ctx context.Context, events []core.SessionEvent) error {
			if holder.actor == nil {
				return nil
			}
			return holder.actor.Append(ctx, events...)
		},
	}
	runner := loop.New(loop.Deps{
		Provider: r.cfg.Provider, Model: r.cfg.Model, ToolSet: set,
		Resolve: func() *tool.ToolSet {
			// Re-resolving each turn is what lets a newly connected MCP server
			// or a reloaded plugin contribute tools without a restart.
			return r.filterTools(tool.Resolve(registry, r.cfg.AllowTools, r.cfg.DenyTools))
		},
		Exec: exec.New(wiring), Hooks: r.deps.Hooks, Rules: r.deps.Rules,
		Bounds: r.cfg.Bounds, System: r.cfg.System, Static: r.cfg.Static,
		Skills:      r.cfg.Skills,
		Source:      r.cfg.Source,
		SkillLoader: r.deps.Skills,
		MemoryDir:   r.deps.MemoryDir,
		// One read-state table per open session: it is what lets a write
		// notice that the file changed while the call waited for approval.
		ReadStates: tool.NewReadState(),
		Shell:      r.deps.Shell,
		Spawner:    r.deps.Spawner,
		Interact:   r.deps.Interact,
		Summarize:  r.deps.Summarize, MaxSteps: r.cfg.MaxSteps,
		MicroThreshold: r.cfg.MicroThreshold, SummaryThreshold: r.cfg.SummaryThreshold,
		Reasoning: r.cfg.Reasoning,
	})
	actor, err := session.NewActor(ctx, session.ActorDeps{
		Log: r.deps.Log, Snapshots: r.deps.Snapshots, Drafts: r.deps.Drafts, Runner: runner,
		Rewinder: r.deps.Rewinder,
		Model:    r.cfg.Model.ID, Toolset: set.Digest(),
		ToolMap:      toolMapFor(registry, r),
		PromptSubmit: r.promptSubmit(),
		Logf:         r.deps.Logf,
	}, id)
	if err != nil {
		return nil, err
	}
	holder.actor = actor
	r.sessionStart(ctx, actor)
	return actor, nil
}

// promptSubmit runs UserPromptSubmit hooks through the actor's turn start. Only
// a hook can reject the prompt; the user's own text is never rewritten.
func (r *Runtime) promptSubmit() func(context.Context, core.SessionID, core.TurnID, string) (string, string) {
	if r.deps.Hooks == nil {
		return nil
	}
	return func(ctx context.Context, sid core.SessionID, turn core.TurnID, text string) (string, string) {
		res := r.deps.Hooks.Run(ctx, hook.UserPromptSubmit, hook.Input{
			Session: sid, Turn: turn, Prompt: text,
		})
		if res.Decision == hook.DecisionDeny {
			return "", res.Reason
		}
		return res.Context, ""
	}
}

// sessionStart appends the context SessionStart hooks supply. It is a reminder
// rather than a system message so the transcript stays truthful about what the
// user wrote.
func (r *Runtime) sessionStart(ctx context.Context, actor *session.Actor) {
	if r.deps.Hooks == nil {
		return
	}
	res := r.deps.Hooks.Run(ctx, hook.SessionStart, hook.Input{Session: actor.ID()})
	if strings.TrimSpace(res.Context) == "" {
		return
	}
	msg := core.Message{
		Role:  core.RoleUser,
		Parts: []core.Part{{Kind: core.PartText, Text: res.Context}},
	}
	_ = actor.Append(ctx, core.SessionEvent{
		Type:    core.TypeMessageReminder,
		Payload: mustJSON(core.MessageData{Message: msg}),
	})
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
			message := fmt.Sprintf("tool %s is unavailable for %s: %v", entry.Canonical, r.cfg.Model.ID, err)
			if r.deps.Diagnostic != nil {
				r.reportedMu.Lock()
				seen := r.reported[message]
				r.reported[message] = true
				r.reportedMu.Unlock()
				if !seen {
					r.deps.Diagnostic(message)
				}
			}
			continue
		}
		entry.Spec.Schema = converted
		kept = append(kept, entry)
	}
	// A large set costs prompt tokens on every request. Past the threshold the
	// non-core tools are listed by name only; tool_search loads one back.
	if len(kept) > 40 {
		for i := range kept {
			switch string(kept[i].Canonical) {
			case "builtin/fs/read", "builtin/fs/write", "builtin/fs/edit",
				"builtin/fs/glob", "builtin/fs/grep", "builtin/tools/shell",
				"builtin/agent/task", "builtin/agent/tool_search":
				continue
			}
			kept[i].Deferred = true
		}
	}
	return tool.NewToolSet(kept)
}

// actorHolder lets the event callback reach the actor that is created after
// the executor.
type actorHolder struct{ actor *session.Actor }

// toolMapFor resolves the current set for turn.started: its digest and the
// model-name to canonical-ID mapping recorded when the digest changes.
func toolMapFor(registry *tool.Registry, r *Runtime) func() (string, map[string]string) {
	return func() (string, map[string]string) {
		set := r.filterTools(tool.Resolve(registry, r.cfg.AllowTools, r.cfg.DenyTools))
		out := make(map[string]string, len(set.Entries))
		for _, entry := range set.Entries {
			out[entry.Model] = string(entry.Canonical)
		}
		return set.Digest(), out
	}
}

func mustJSON(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}
