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

type Config struct {
	Provider         llm.Provider
	Model            llm.ModelInfo
	System           string
	Static           []string
	Environment      func() prompt.EnvInfo
	Subagent         bool
	Skills           prompt.SkillSource
	Source           prompt.StaticSource
	Bounds           policy.Boundaries
	MaxSteps         int
	MicroThreshold   float64
	SummaryThreshold float64
	OutputDir        string
	Reasoning        func() string
	AllowTools       []tool.ID
	DenyTools        []tool.ID
}

type Deps struct {
	Log        store.EventLog
	Snapshots  store.SnapshotStore
	Drafts     store.DraftStore
	Blobs      store.BlobStore
	Tools      *tool.Registry
	Interact   core.Interactor
	Hooks      *hook.Set
	Rules      policy.RuleStore
	Changes    exec.Tracker
	Rewinder   session.Rewinder
	Shell      tool.ShellRunner
	Tasks      *tasks.Registry
	Skills     tool.SkillLoader
	MemoryDir  string
	Spawner    tool.Spawner
	Diagnostic func(message string)
	Logf       func(format string, args ...any)
	Summarize  prompt.SummarizeFunc
}

type Runtime struct {
	cfg        Config
	deps       Deps
	reportedMu sync.Mutex
	reported   map[string]bool
}

func NewRuntime(cfg Config, deps Deps) *Runtime {
	if deps.Tasks == nil {
		deps.Tasks = tasks.New("")
	}
	return &Runtime{cfg: cfg, deps: deps, reported: map[string]bool{}}
}

func (r *Runtime) Open(ctx context.Context, id core.SessionID) (*session.Actor, error) {
	if r.cfg.Provider == nil {
		return nil, errs.Newf(errs.ErrInvalid, "runtime has no model provider")
	}
	if r.deps.Log == nil {
		return nil, errs.Newf(errs.ErrInvalid, "runtime has no event log")
	}
	holder := &actorHolder{}
	registry := r.deps.Tools
	if registry == nil {
		registry = tool.NewRegistry()
	}
	set := r.filterTools(tool.Resolve(registry, r.cfg.AllowTools, r.cfg.DenyTools))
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
		ReadStates:  readStates,
		Shell:       r.deps.Shell,
		Spawner:     r.deps.Spawner,
		Interact:    r.deps.Interact,
		Summarize:   r.deps.Summarize, MaxSteps: r.cfg.MaxSteps, Subagent: r.cfg.Subagent,
		MicroThreshold: r.cfg.MicroThreshold, SummaryThreshold: r.cfg.SummaryThreshold,
		Reasoning: r.cfg.Reasoning, Logf: r.deps.Logf,
	})
	var branchSummary func(ctx context.Context, abandoned []core.Message) (string, core.TokenUsage, error)
	if r.deps.Summarize != nil {
		branchSummary = func(ctx context.Context, abandoned []core.Message) (string, core.TokenUsage, error) {
			return prompt.BranchSummary(ctx, abandoned, r.deps.Summarize)
		}
	}
	actor, err := session.NewActor(ctx, session.ActorDeps{
		Log: r.deps.Log, Snapshots: r.deps.Snapshots, Drafts: r.deps.Drafts, Runner: runner,
		Rewinder:      r.deps.Rewinder,
		Model:         r.cfg.Model.ID,
		Toolset:       set.Digest(),
		ToolMap:       toolMapFor(registry, r),
		PromptSubmit:  r.promptSubmit(),
		OnClose:       r.sessionEnd(),
		BranchSummary: branchSummary,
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

func (r *Runtime) filterTools(set *tool.ToolSet) *tool.ToolSet {
	dialect := r.cfg.Model.Caps.SchemaDialect
	kept := make([]tool.Entry, 0, len(set.Entries))
	if dialect == "" {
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
	for i := range kept {
		if deferByDefault(kept[i].Canonical) {
			kept[i].Deferred = true
		}
	}
	return tool.NewToolSet(kept)
}

func deferByDefault(id tool.ID) bool {
	switch string(id) {
	case "builtin/web/fetch", "builtin/web/search", "builtin/prompt/skill", "builtin/memory/memory":
		return true
	}
	name := string(id)
	return strings.HasPrefix(name, "mcp/") || strings.HasPrefix(name, "plugin/")
}

type actorHolder struct{ actor *session.Actor }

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
