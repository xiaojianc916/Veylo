package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/exec"
	"veylo/internal/agent/hook"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/loop"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/session"
	"veylo/internal/agent/spill"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tasks"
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
	// Environment supplies the model-visible environment and git snapshot.
	// Nil derives cwd/platform/shell from the workspace.
	Environment func() prompt.EnvInfo
	// Subagent marks this runtime as a delegated child, so its lifecycle hooks
	// are SubagentStart/SubagentStop instead of SessionStart/SessionEnd.
	Subagent bool
	Skills   prompt.SkillSource
	Source   prompt.StaticSource
	Bounds   policy.Boundaries
	MaxSteps int
	// MicroThreshold and SummaryThreshold are the compaction fractions; zero
	// uses the prompt defaults (0.70 / 0.85).
	MicroThreshold   float64
	SummaryThreshold float64
	// OutputDir is where oversized tool output is spilled so the model can page
	// through it. Empty disables spilling.
	OutputDir string
	// ToolSurface selects the turn-1 tool list. Empty or "tiered" keeps rarely
	// used and external tools behind tool_search; "full" sends every schema.
	ToolSurface string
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
	// Tasks is the background task registry. Nil creates one per runtime, so
	// Bash background, TaskOutput and TaskStop work out of the box; an app
	// that wants to survive restarts supplies its own with a data directory.
	Tasks *tasks.Registry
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
	// Summarize compacts history when the context budget runs out. It receives
	// the request shape the loop built, so a cached compaction can reuse the
	// session's own system prompt and tools.
	Summarize prompt.SummarizeFunc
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
	if deps.Tasks == nil {
		deps.Tasks = tasks.New("")
	}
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
	// One spiller serves both directions: the executor writes oversized results
	// into it, and read/grep resolve the references it hands out.
	spiller := spill.New(r.cfg.OutputDir)
	// Keep the port nil when no data directory was configured: a typed nil in an
	// interface would answer "unknown artifact" instead of "no store".
	var artifacts tool.Artifacts
	if spiller != nil {
		artifacts = spiller
	}
	wiring := exec.Deps{
		Hooks: r.deps.Hooks, Interactor: r.deps.Interact, Rules: r.deps.Rules,
		Changes: r.deps.Changes, Blobs: r.deps.Blobs,
		Spill: spiller,
		Emit: func(ctx context.Context, events []core.SessionEvent) error {
			if holder.actor == nil {
				return nil
			}
			return holder.actor.Append(ctx, events...)
		},
	}
	readStates := tool.NewReadState()
	runner := loop.New(loop.Deps{
		Provider: r.cfg.Provider, Model: r.cfg.Model, ToolSet: set,
		Resolve: func() *tool.ToolSet {
			// Re-resolving each turn is what lets a newly connected MCP server
			// or a reloaded plugin contribute tools without a restart.
			return r.filterTools(tool.Resolve(registry, r.cfg.AllowTools, r.cfg.DenyTools))
		},
		Exec: exec.New(wiring), Hooks: r.deps.Hooks, Rules: r.deps.Rules,
		Bounds: r.cfg.Bounds, System: r.cfg.System, Static: r.cfg.Static,
		Environment: r.cfg.Environment,
		Skills:      r.cfg.Skills,
		Source:      r.cfg.Source,
		SkillLoader: r.deps.Skills,
		MemoryDir:   r.deps.MemoryDir,
		Blobs:       r.deps.Blobs,
		Artifacts:   artifacts,
		Tasks:       r.deps.Tasks,
		// One read-state table per open session: it is what lets a write
		// notice that the file changed while the call waited for approval.
		ReadStates: readStates,
		Shell:      r.deps.Shell,
		Spawner:    r.deps.Spawner,
		Interact:   r.deps.Interact,
		Summarize:  r.deps.Summarize, MaxSteps: r.cfg.MaxSteps, Subagent: r.cfg.Subagent,
		MicroThreshold: r.cfg.MicroThreshold, SummaryThreshold: r.cfg.SummaryThreshold,
		Reasoning: r.cfg.Reasoning, Logf: r.deps.Logf,
	})
	actor, err := session.NewActor(ctx, session.ActorDeps{
		Log: r.deps.Log, Snapshots: r.deps.Snapshots, Drafts: r.deps.Drafts, Runner: runner,
		Rewinder: r.deps.Rewinder,
		Model:    r.cfg.Model.ID, Toolset: set.Digest(),
		ToolMap:      toolMapFor(registry, r),
		PromptSubmit: r.promptSubmit(),
		OnClose:      r.sessionEnd(),
		Logf:         r.deps.Logf,
	}, id)
	if err != nil {
		return nil, err
	}
	holder.actor = actor
	hydrateReadStates(readStates, actor.Snapshot().Messages, r.cfg.Bounds.WorkspaceRoot)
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
	event := hook.SessionStart
	if r.cfg.Subagent {
		event = hook.SubagentStart
	}
	res := r.deps.Hooks.Run(ctx, event, hook.Input{Session: actor.ID()})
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

// hydrateReadStates rebuilds read-before-edit credentials from persisted Read
// tool results, so resuming a thread does not force the model to re-read every
// file. The display carries the stat the read saw; if the file changed since,
// readStateIssue rejects the edit with the stale message instead of trusting
// the historical content.
func hydrateReadStates(state *tool.ReadState, messages []core.Message, workspaceRoot string) {
	if state == nil {
		return
	}
	for _, message := range messages {
		for _, part := range message.Parts {
			if part.Kind != core.PartToolResult || part.Result == nil || len(part.Result.Display) == 0 {
				continue
			}
			var doc struct {
				Kind    string `json:"kind"`
				Path    string `json:"path"`
				Hash    string `json:"hash"`
				Size    int64  `json:"size"`
				MtimeMS int64  `json:"mtimeMs"`
				Offset  int    `json:"offset"`
				Limit   int    `json:"limit"`
				Partial bool   `json:"partial"`
			}
			if json.Unmarshal(part.Result.Display, &doc) != nil || doc.Kind != "read" || doc.Path == "" {
				continue
			}
			abs := doc.Path
			if !filepath.IsAbs(abs) {
				abs = filepath.Join(workspaceRoot, abs)
			}
			state.Remember(abs, tool.ReadEntry{
				Hash: doc.Hash, Offset: doc.Offset, Limit: doc.Limit,
				Size: doc.Size, ModTime: time.UnixMilli(doc.MtimeMS),
				Source: "read", Partial: doc.Partial,
			})
		}
	}
}

// sessionEnd returns the OnClose hook for this runtime.
func (r *Runtime) sessionEnd() func(context.Context) {
	if r.deps.Hooks == nil {
		return nil
	}
	event := hook.SessionEnd
	if r.cfg.Subagent {
		event = hook.SubagentStop
	}
	return func(ctx context.Context) {
		_ = r.deps.Hooks.Run(ctx, event, hook.Input{})
	}
}

// filterTools drops tools whose schema the model's dialect cannot express and
// stores the converted schema for the rest. The model never sees a tool it
// would reject, and the omission is reported instead of being silent.
func (r *Runtime) filterTools(set *tool.ToolSet) *tool.ToolSet {
	dialect := r.cfg.Model.Caps.SchemaDialect
	kept := make([]tool.Entry, 0, len(set.Entries))
	if dialect == "" {
		// No dialect means every schema passes through, but the tool-count
		// deferral below still applies: it is about prompt size, not schema
		// shape.
		kept = append(kept, set.Entries...)
	} else {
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
	}
	// The turn-1 surface is tiered: rarely used built-ins and every external
	// tool stay behind tool_search, so the prompt carries fewer schemas and the
	// model chooses from a shorter list. "full" keeps the old behavior.
	if r.cfg.ToolSurface == "full" {
		if len(kept) > 40 {
			for i := range kept {
				if !coreTool(kept[i].Canonical) {
					kept[i].Deferred = true
				}
			}
		}
	} else {
		for i := range kept {
			if deferByDefault(kept[i].Canonical) {
				kept[i].Deferred = true
			}
		}
	}
	return tool.NewToolSet(kept)
}

// deferByDefault reports the tools that rarely earn their schema on turn 1:
// the web, skills, user memory and everything installed by MCP or a plugin.
// They stay callable through tool_search.
func deferByDefault(id tool.ID) bool {
	switch string(id) {
	case "builtin/web/fetch", "builtin/web/search", "builtin/prompt/skill", "builtin/memory/memory":
		return true
	}
	name := string(id)
	return strings.HasPrefix(name, "mcp/") || strings.HasPrefix(name, "plugin/")
}

// coreTool is the always-listed set used when the surface is "full" and the
// registry is large: the tools a turn almost always needs.
func coreTool(id tool.ID) bool {
	switch string(id) {
	case "builtin/fs/read", "builtin/fs/write", "builtin/fs/edit",
		"builtin/fs/apply_patch", "builtin/fs/glob", "builtin/fs/grep",
		"builtin/tools/shell", "builtin/agent/task", "builtin/agent/task_output",
		"builtin/agent/task_stop", "builtin/agent/enter_plan_mode",
		"builtin/agent/exit_plan_mode", "builtin/agent/tool_search":
		return true
	}
	return false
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
