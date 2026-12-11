// Package loop is the turn and step state machine: it assembles context, calls
// the model, hands tool calls to the four-phase executor, and decides when a
// turn ends.
//
// The loop owns no session state. It appends events through the session actor
// and reads its projection, which keeps the actor the single writer and makes
// every step observable.
package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/exec"
	"veylo/internal/agent/hook"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/session"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tasks"
	"veylo/internal/agent/tool"
)

type Deps struct {
	Provider llm.Provider
	Model    llm.ModelInfo
	ToolSet  *tool.ToolSet
	// Resolve returns the tool set for the turn about to start. It is how MCP
	// and plugin tool-list changes apply at the next turn boundary without
	// reopening the session; nil keeps ToolSet.
	Resolve func() *tool.ToolSet
	Exec    *exec.Executor
	Hooks   *hook.Set
	Rules   policy.RuleStore
	Bounds  policy.Boundaries
	// System and Static feed the prompt. An empty System uses
	// prompt.DefaultSystem, so the library works without a product prompt.
	System string
	Static []string
	// Environment supplies the model-visible environment and git snapshot.
	// Nil derives a basic one from the workspace and the model ID.
	Environment func() prompt.EnvInfo
	// Now supplies the clock for the current-date block. Nil uses time.Now.
	Now func() time.Time
	// Skills adds the workspace's skill directory to Static for each turn.
	Skills prompt.SkillSource
	// Source adds project instructions and the memory index to Static.
	Source prompt.StaticSource
	// SkillLoader loads skill bodies for the skill tool at call time.
	SkillLoader tool.SkillLoader
	// ReadStates detects a file changed between a read and a write (TOCTOU).
	// Nil disables the check.
	ReadStates *tool.ReadState
	// Shell runs child processes; nil makes the shell tool use os/exec.
	Shell tool.ShellRunner
	// MemoryDir is the user-level memory root the memory tool reads and writes.
	MemoryDir string
	// Blobs stores media a tool returns, so the event log keeps a reference.
	Blobs store.BlobStore
	// Tasks is the registry background shell commands and subagents share with
	// TaskOutput and TaskStop. Nil disables background execution.
	Tasks *tasks.Registry
	// Spawner creates child sessions for the task tool.
	Spawner tool.Spawner
	// Interact answers ask_user and submit_plan; nil disables them.
	Interact core.Interactor
	// Summarize compacts history when the budget runs out. Nil disables
	// summary compaction.
	Summarize func(ctx context.Context, old []core.Message) (string, error)
	// Reasoning returns the provider effort for each model call, so a level
	// changed between turns applies without rebuilding the engine. Nil sends
	// the provider's default.
	Reasoning func() string
	// MaxSteps ends a turn after this many model calls. Zero means 100.
	MaxSteps int
	// KeepResults is how many recent tool results microcompaction leaves
	// intact.
	KeepResults int
	// MicroThreshold and SummaryThreshold are the compaction fractions; zero
	// uses prompt.MicroThreshold and prompt.SummaryThreshold.
	MicroThreshold   float64
	SummaryThreshold float64
}

type Engine struct {
	deps Deps
}

func New(deps Deps) *Engine {
	if deps.MaxSteps <= 0 {
		deps.MaxSteps = 100
	}
	if deps.KeepResults <= 0 {
		deps.KeepResults = 8
	}
	return &Engine{deps: deps}
}

// RunTurn implements session.Runner.
func (e *Engine) RunTurn(ctx context.Context, s *session.Actor, in session.TurnInput) (session.TurnResult, error) {
	mode := policy.ModeAsk
	if in.Mode != "" {
		m, err := policy.ParseMode(in.Mode)
		if err != nil {
			return session.TurnResult{}, err
		}
		mode = m
	}
	usage := core.TokenUsage{}
	modelName := e.deps.Model.ID
	if in.Model != "" {
		// A model switch set on the session takes effect at this turn boundary.
		modelName = in.Model
	}
	// The plan-mode tools change the posture mid-turn. The cell is the
	// turn-local truth; the actor owns the durable mode for the next turn.
	modes := &modeCell{mode: mode}
	machine := core.NewTurnMachine(in.Turn)
	setPhase(s, machine, core.PhaseProcessingInput, 0)
	system := e.deps.System
	if strings.TrimSpace(system) == "" {
		system = prompt.DefaultSystem()
	}
	environment := e.environment()
	history := s.Snapshot().History
	compactedOnce := false
	continuations := 0
	repeats := map[string]int{}

	for step := 0; ; step++ {
		if step >= e.deps.MaxSteps {
			return session.TurnResult{Status: "completed", Reason: "step_limit", Usage: usage, Model: modelName}, nil
		}
		mode = modes.Get()
		setPhase(s, machine, core.PhaseAwaitingModel, step)
		// Steering takes effect at a step boundary.
		for _, text := range s.DrainSteer() {
			msg := core.Message{ID: string(core.NewCallID()), Role: core.RoleUser,
				Parts: []core.Part{{Kind: core.PartText, Text: "User interjection: " + text}}}
			if err := s.Append(ctx, core.SessionEvent{
				Type: core.TypeMessageUser, Turn: in.Turn, Step: step, Payload: must(core.MessageData{Message: msg}),
			}); err != nil {
				return session.TurnResult{}, err
			}
			history = s.Snapshot().History
		}

		history = e.compactIfNeeded(ctx, s, history, in.Turn, step, false)
		static := append([]string(nil), environment.Sections()...)
		static = append(static, e.deps.Static...)
		if e.deps.Source != nil {
			static = append(append([]string(nil), static...), e.deps.Source.Static(in.Workspace)...)
		}
		if e.deps.Skills != nil && in.Workspace != "" {
			if listing := strings.TrimSpace(e.deps.Skills.Listing(in.Workspace)); listing != "" {
				static = append(append([]string(nil), static...), listing)
			}
		}
		toolSet := e.deps.ToolSet
		if e.deps.Resolve != nil {
			if current := e.deps.Resolve(); current != nil {
				toolSet = current
			}
		}
		toolSet = modeTools(toolSet, mode)
		dynamic := e.dynamicReminders(s)
		if mode == policy.ModePlan {
			dynamic = append(dynamic, "Plan mode is active. Writes and side-effecting shell commands are denied until the plan is approved; explore with read-only tools and submit the plan.")
		}
		if window := e.deps.Model.ContextWindow; window > 0 {
			if used := prompt.Estimate(history); used*4 >= window*3 {
				dynamic = append(dynamic, fmt.Sprintf("Context is about %d%% full. Prefer targeted reads and cite file paths instead of pasting large blocks; older turns may be summarized soon.", used*100/window))
			}
		}
		if remaining := e.deps.MaxSteps - step; remaining > 0 && remaining <= 3 {
			dynamic = append(dynamic, fmt.Sprintf("Only %d model step(s) remain before this turn stops. Finish the current task, or summarize what is left.", remaining))
		}
		dynamic = append(dynamic, prompt.DateBlock(e.now()))
		assembled := prompt.Assemble(prompt.Input{
			System: system, Tools: e.toolDefs(toolSet), Static: static,
			History: history, Dynamic: dynamic,
		})

		message, trace, finishReason, err := e.stream(ctx, s, step, assembled, modelName)
		if err != nil {
			usage = usage.Add(trace.Usage)
			// A partial answer is preserved even when the turn fails or is
			// cancelled: losing what the model already said makes "continue"
			// impossible.
			if len(message.Parts) > 0 {
				message.Truncated = true
				if aerr := s.Append(ctx, core.SessionEvent{
					Type: core.TypeMessageAssistant, Turn: in.Turn, Step: step,
					Payload: must(core.MessageData{Message: message, Trace: tracePtr(trace)}),
				}); aerr != nil {
					return session.TurnResult{}, aerr
				}
				settleLive(s)
			}
			if errors.Is(ctx.Err(), context.Canceled) {
				machine.Fail("cancelled")
				s.UpdateLive(func(l *session.LiveState) { l.Phase = core.PhaseError })
				return session.TurnResult{Status: "cancelled", Usage: usage, Model: modelName}, nil
			}
			// Overflow: compact once and retry the same step.
			if llm.IsContextOverflow(err) && !compactedOnce {
				compactedOnce = true
				history = e.compactIfNeeded(ctx, s, history, in.Turn, step, true)
				step--
				continue
			}
			machine.Fail(err.Error())
			s.UpdateLive(func(l *session.LiveState) { l.Phase = core.PhaseError })
			return session.TurnResult{
				Status: "failed", Reason: err.Error(), Code: errorCode(err),
				Usage: usage, Model: modelName,
			}, nil
		}
		setPhase(s, machine, core.PhaseStreaming, step)
		usage = usage.Add(trace.Usage)
		// Freeze each call's canonical ID into the persisted message, so replay
		// does not depend on what the registry looks like later.
		for i := range message.Parts {
			part := &message.Parts[i]
			if part.Kind == core.PartToolCall && part.Call != nil && part.Call.Canonical == "" {
				if entry, ok := toolSet.Lookup(part.Call.Name); ok {
					part.Call.Canonical = string(entry.Canonical)
				}
			}
		}
		if err := s.Append(ctx, core.SessionEvent{
			Type: core.TypeMessageAssistant, Turn: in.Turn, Step: step,
			Payload: must(core.MessageData{Message: message, Trace: tracePtr(trace)}),
		}); err != nil {
			return session.TurnResult{}, err
		}
		settleLive(s)

		calls := callsOf(message)
		if len(calls) == 0 {
			// A reply cut off by the output limit is continued instead of
			// being reported as a complete answer. The cap prevents a model
			// that keeps hitting the limit from looping forever.
			if isLengthStop(finishReason) && continuations < 3 {
				continuations++
				setPhase(s, machine, core.PhaseAggregatingResults, step)
				_ = e.remind(ctx, s, in.Turn, step, "Your previous reply was cut off by the output token limit. Continue exactly where it stopped; do not repeat the earlier text.")
				history = s.Snapshot().History
				continue
			}
			if e.deps.Hooks != nil {
				res := e.deps.Hooks.StopRun(ctx, hook.Input{Session: s.ID(), Turn: in.Turn})
				if res.Context != "" {
					e.remind(ctx, s, in.Turn, step, res.Context)
				}
				if res.Continue {
					reason := res.Reason
					if reason == "" {
						reason = "Continue: there is more work to do."
					}
					setPhase(s, machine, core.PhaseAggregatingResults, step)
					e.remind(ctx, s, in.Turn, step, reason)
					history = s.Snapshot().History
					continue
				}
			}
			setPhase(s, machine, core.PhaseCompleting, step)
			return session.TurnResult{Status: "completed", Usage: usage, Model: modelName}, nil
		}

		rules, err := e.rules(ctx, s)
		if err != nil {
			return session.TurnResult{}, err
		}
		// Three identical calls in a row usually mean the model is stuck; a
		// reminder is injected rather than stopping a turn that may be right.
		repeat := ""
		for _, call := range calls {
			key := call.Name + "\x00" + string(call.Args)
			repeats[key]++
			if repeats[key] == 3 {
				repeat = call.Name
			}
		}
		setPhase(s, machine, core.PhaseSchedulingTools, step)
		setPhase(s, machine, core.PhaseExecutingTools, step)
		e.deps.Exec.Run(ctx, exec.Request{
			Session: s.ID(), Turn: in.Turn, Step: step,
			Mode: mode, ToolSet: toolSet, Bounds: e.deps.Bounds,
			Rules: rules, Headless: false,
			OnPhase: func(name string) {
				switch name {
				case "awaiting_permission":
					setPhase(s, machine, core.PhaseAwaitingPermission, step)
				case "executing_tools":
					setPhase(s, machine, core.PhaseExecutingTools, step)
				}
			},
			Env: tool.Env{
				Session:       s.ID(),
				WorkspaceRoot: e.deps.Bounds.WorkspaceRoot,
				MemoryDir:     e.deps.MemoryDir,
				Skills:        e.deps.SkillLoader,
				Spawner:       e.deps.Spawner,
				Interact:      e.toolInteractor(s, in.Turn, step),
				ReadStates:    e.deps.ReadStates,
				Tools:         toolSet,
				Shell:         e.deps.Shell,
				Blobs:         e.deps.Blobs,
				Tasks:         e.deps.Tasks,
				Todos:         func() []core.TodoItem { return s.Snapshot().Todos },
				CurrentMode:   func() string { return modes.Get().String() },
				SetMode: func(next string) error {
					if err := s.SetMode(ctx, next); err != nil {
						return err
					}
					parsed, err := policy.ParseMode(next)
					if err != nil {
						return err
					}
					modes.Set(parsed)
					return nil
				},
			},
		}, calls)
		setPhase(s, machine, core.PhaseAggregatingResults, step)
		if repeat != "" {
			_ = e.remind(ctx, s, in.Turn, step, fmt.Sprintf(
				"You have called %s three times with the same arguments. Check the result before calling it again.", repeat))
		}
		history = s.Snapshot().History
	}
}

func (e *Engine) stream(ctx context.Context, s *session.Actor, step int, assembled prompt.Prompt, model string) (core.Message, core.MessageTrace, string, error) {
	if model == "" {
		model = e.deps.Model.ID
	}
	req := llm.Request{
		Model:       model,
		System:      assembled.System,
		Messages:    assembled.Messages,
		Tools:       toSchemas(assembled.Tools),
		MaxTokens:   e.deps.Model.MaxOutput,
		Temperature: 0.7,
		Cache:       e.deps.Model.Caps.PromptCache,
		Media:       e.mediaLoader(),
	}
	if e.deps.Reasoning != nil {
		req.Reasoning = e.deps.Reasoning()
	}
	var stream llm.Stream
	started := time.Now()
	err := llm.Retry(ctx, llm.RetryPolicy{MaxAttempts: 4, BaseDelay: 500 * time.Millisecond}, func(ctx context.Context) error {
		var err error
		stream, err = e.deps.Provider.Stream(ctx, req)
		return err
	})
	if err != nil {
		return core.Message{}, core.MessageTrace{}, "", err
	}
	defer stream.Close()

	message := core.Message{ID: string(core.NewCallID()), Role: core.RoleAssistant, CreatedAt: time.Now(), Model: e.deps.Model.ID}
	calls := llm.NewCalls()
	var usage core.TokenUsage
	trace := core.MessageTrace{StartedAt: started}
	finishReason := ""
	contentSeen := false
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			trace.CompletedAt = time.Now()
			break
		}
		if err != nil {
			trace.CompletedAt = time.Now()
			if !contentSeen {
				return core.Message{}, trace, "", err
			}
			// A broken stream after content is not retried: repeating could
			// duplicate tool calls. Keep the text and fail the turn.
			message.Truncated = true
			message.Parts = append(message.Parts, core.Part{Kind: core.PartText, Text: "\n[stream interrupted]"})
			return message, trace, finishReason, err
		}
		switch chunk.Kind {
		case llm.StreamText:
			contentSeen = true
			traceFirstToken(&trace)
			appendText(&message, core.PartText, chunk.Text)
			s.UpdateLive(func(l *session.LiveState) { l.Step = step; l.Text += chunk.Text })
		case llm.StreamReasoning:
			contentSeen = true
			traceFirstToken(&trace)
			if chunk.Opaque != nil {
				message.Parts = append(message.Parts, core.Part{Kind: core.PartReasoning, Opaque: chunk.Opaque})
				continue
			}
			appendText(&message, core.PartReasoning, chunk.Text)
			s.UpdateLive(func(l *session.LiveState) { l.Step = step; l.Reasoning += chunk.Text })
		case llm.StreamCall:
			contentSeen = true
			traceFirstToken(&trace)
			calls.Add(*chunk.Call)
			s.UpdateLive(func(l *session.LiveState) {
				l.Step = step
				if l.Calls == nil {
					l.Calls = map[core.CallID]string{}
				}
				_ = chunk
			})
		case llm.StreamUsage:
			if chunk.Usage != nil {
				usage = usage.Add(*chunk.Usage)
				trace.Usage = usage
				trace.UsageReported = true
			}
		case llm.StreamDone:
			if chunk.Reason != "" {
				finishReason = chunk.Reason
			}
		}
	}
	for _, call := range calls.Complete() {
		cp := call
		if !json.Valid(cp.Args) {
			// Arguments are assembled from model-controlled fragments; a
			// provider that stops mid-token leaves invalid JSON, which cannot
			// be persisted as a RawMessage. Normalize it here so the turn
			// survives and the schema validator rejects the call with a
			// model-visible error instead of the process panicking.
			cp.Args = json.RawMessage(`{}`)
		}
		message.Parts = append(message.Parts, core.Part{Kind: core.PartToolCall, Call: &cp})
	}
	// An empty stream is not a successful turn: without this the conversation
	// records a completed reply with no content, and the user sees nothing at
	// all — no text and no error — as if the message was never sent.
	if len(message.Parts) == 0 {
		return core.Message{}, trace, finishReason, errors.New("the model returned an empty response")
	}
	trace.Usage = usage
	return message, trace, finishReason, nil
}

// traceFirstToken stamps the first content chunk of a request. Providers that
// stream usage before content still get the right first-token delay.
func traceFirstToken(trace *core.MessageTrace) {
	if trace.FirstTokenAt.IsZero() {
		trace.FirstTokenAt = time.Now()
	}
}

// tracePtr returns the trace pointer a message payload stores, or nil when the
// request recorded nothing worth keeping.
func tracePtr(trace core.MessageTrace) *core.MessageTrace {
	if trace.StartedAt.IsZero() && trace.CompletedAt.IsZero() && trace.Usage == (core.TokenUsage{}) {
		return nil
	}
	return &trace
}

func appendText(m *core.Message, kind core.PartKind, text string) {
	if text == "" {
		return
	}
	if n := len(m.Parts); n > 0 && m.Parts[n-1].Kind == kind && m.Parts[n-1].Opaque == nil {
		m.Parts[n-1].Text += text
		return
	}
	m.Parts = append(m.Parts, core.Part{Kind: kind, Text: text})
}

// toolInteractor records ask_user and submit_plan interactions as persistent
// events before handing them to the real interactor; approvals are recorded by
// the executor.
func (e *Engine) toolInteractor(s *session.Actor, turn core.TurnID, step int) core.Interactor {
	if e.deps.Interact == nil {
		return nil
	}
	return &recordedInteractor{inner: e.deps.Interact, actor: s, turn: turn, step: step}
}

// recordedInteractor persists the request and the resolution around the real
// interaction, which is what crash recovery and the timeline read.
type recordedInteractor struct {
	inner core.Interactor
	actor *session.Actor
	turn  core.TurnID
	step  int
}

// Request implements core.Interactor.
func (r *recordedInteractor) Request(ctx context.Context, in core.Interaction) (core.Response, error) {
	if in.ID == "" {
		in.ID = core.NewInteractionID()
	}
	in.Session = r.actor.ID()
	in.Turn = r.turn
	if err := r.actor.Append(ctx, core.SessionEvent{
		Type: core.TypeInteractionRequested, Turn: r.turn, Step: r.step,
		Payload: must(core.InteractionRequestedData{Interaction: in}),
	}); err != nil {
		return core.Response{}, err
	}
	resp, err := r.inner.Request(ctx, in)
	by := "user"
	if !resp.Answered {
		by = "expired"
	}
	_ = r.actor.Append(ctx, core.SessionEvent{
		Type: core.TypeInteractionResolved, Turn: r.turn, Step: r.step,
		Payload: must(core.InteractionResolvedData{ID: in.ID, By: by, Answer: resp.Data}),
	})
	return resp, err
}

func (e *Engine) compactIfNeeded(ctx context.Context, s *session.Actor, history []core.Message, turn core.TurnID, step int, force bool) []core.Message {
	window := e.deps.Model.ContextWindow
	if window <= 0 {
		return history
	}
	used := prompt.Estimate(history)
	action := prompt.DecideAt(used, window, e.deps.MicroThreshold, e.deps.SummaryThreshold)
	if force {
		action = prompt.ActionSummary
	}
	switch action {
	case prompt.ActionMicro:
		out, changed := prompt.Microcompact(history, e.deps.KeepResults)
		if changed > 0 {
			_ = s.Append(ctx, core.SessionEvent{
				Type: core.TypeCompactMicro, Turn: turn, Step: step,
				Payload: must(core.CompactMicroData{Calls: changed}),
			})
			return out
		}
	case prompt.ActionSummary:
		if e.deps.Summarize == nil {
			return history
		}
		// PreCompact hooks may name facts the summary must keep. They cannot
		// block compaction, so a failure is just a diagnostic.
		summarize := e.deps.Summarize
		if e.deps.Hooks != nil {
			if res := e.deps.Hooks.Run(ctx, hook.PreCompact, hook.Input{Session: s.ID(), Turn: turn}); strings.TrimSpace(res.Context) != "" {
				notes := res.Context
				summarize = func(ctx context.Context, old []core.Message) (string, error) {
					text, err := e.deps.Summarize(ctx, old)
					if err != nil {
						return text, err
					}
					return text + "\n\nFacts to preserve:\n" + notes, nil
				}
			}
		}
		keep := e.deps.KeepResults + 4
		summary, err := prompt.Compact(ctx, history, keep, s.Seq(), summarize)
		if err == nil && summary.Text != "" {
			_ = s.Append(ctx, core.SessionEvent{
				Type: core.TypeCompactBoundary, Turn: turn, Step: step,
				Payload: must(core.CompactBoundaryData{UptoSeq: summary.UptoSeq, Summary: summary.Text}),
			})
			if e.deps.Hooks != nil {
				_ = e.deps.Hooks.Run(ctx, hook.PostCompact, hook.Input{Session: s.ID(), Turn: turn})
			}
			// Re-attach the newest full reads the summary dropped. The reminder
			// is persisted after the boundary, so it survives subsequent steps
			// (history is re-read from the projection after tool execution).
			if restored := restoredReadFiles(history, keep, e.deps.Bounds.WorkspaceRoot); restored != "" {
				_ = e.remind(ctx, s, turn, step, restored)
				summary.Messages = append(summary.Messages, core.Message{
					Role:  core.RoleUser,
					Parts: []core.Part{{Kind: core.PartText, Text: restored}},
				})
			}
			return summary.Messages
		}
	}
	return history
}

func (e *Engine) toolDefs(set *tool.ToolSet) []prompt.ToolDef {
	if set == nil {
		return nil
	}
	out := make([]prompt.ToolDef, 0, len(set.Entries))
	for _, entry := range set.Entries {
		out = append(out, prompt.ToolDef{
			Name: entry.Model, Description: entry.Spec.Description,
			Parameters: entry.Spec.Schema, Deferred: entry.Deferred,
		})
	}
	return out
}

// modeTools applies the mode's tool visibility. Plan mode hides tools that can
// only write, so the model is not offered an edit the policy would deny on
// every call; tools that can be read-only (shell) stay, because only their
// plan knows which command is being run.
func modeTools(set *tool.ToolSet, mode policy.Mode) *tool.ToolSet {
	if set == nil || mode != policy.ModePlan {
		return set
	}
	entries := make([]tool.Entry, 0, len(set.Entries))
	for _, e := range set.Entries {
		if e.Spec.MaxEffects.Has(tool.EffectWrite) && !e.Spec.MaxEffects.Has(tool.EffectExec) {
			continue
		}
		entries = append(entries, e)
	}
	if len(entries) == len(set.Entries) {
		return set
	}
	return tool.NewToolSet(entries)
}

// errorCode classifies a failed turn for turn.ended.code. It prefers the
// provider's HTTP status, so the UI can explain a failure without parsing the
// message text.
func errorCode(err error) string {
	var api *llm.APIError
	if errors.As(err, &api) {
		switch {
		case api.Status == 401 || api.Status == 403:
			return "auth"
		case api.Status == 400 || api.Status == 404 || api.Status == 422:
			return "invalid_request"
		case api.Status == 429:
			return "rate_limited"
		case api.Status >= 500:
			return "server_error"
		}
		return "api_error"
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return "network"
	}
	return "error"
}

// remind appends a model-visible note that is not user-authored, so a hook's
// instruction never masquerades as something the user typed.
func (e *Engine) remind(ctx context.Context, s *session.Actor, turn core.TurnID, step int, text string) error {
	msg := core.Message{
		ID: string(core.NewCallID()), Role: core.RoleUser,
		Parts: []core.Part{{Kind: core.PartText, Text: text}},
	}
	return s.Append(ctx, core.SessionEvent{
		Type: core.TypeMessageReminder, Turn: turn, Step: step,
		Payload: must(core.MessageData{Message: msg}),
	})
}

func (e *Engine) rules(ctx context.Context, s *session.Actor) ([]policy.Rule, error) {
	if e.deps.Rules == nil {
		return nil, nil
	}
	return e.deps.Rules.Rules(string(s.ID()), e.deps.Bounds.WorkspaceRoot)
}

func (e *Engine) dynamicReminders(s *session.Actor) []string {
	snap := s.Snapshot()
	var out []string
	if snap.Running && len(snap.Pending) > 0 {
		out = append(out, fmt.Sprintf("%d interaction(s) are waiting for an answer.", len(snap.Pending)))
	}
	if reminder := todoReminder(snap.Todos); reminder != "" {
		out = append(out, reminder)
	}
	return out
}

// todoReminder restates the open items so a long turn does not lose the plan.
func todoReminder(todos []core.TodoItem) string {
	var open []string
	for _, item := range todos {
		if item.Status == core.TodoCompleted {
			continue
		}
		mark := "[ ]"
		if item.Status == core.TodoInProgress {
			mark = "[~]"
		}
		open = append(open, mark+" "+item.Content)
	}
	if len(open) == 0 {
		return ""
	}
	return "Current todo list:\n" + strings.Join(open, "\n")
}

func callsOf(m core.Message) []tool.Call {
	var out []tool.Call
	for _, p := range m.Parts {
		if p.Kind == core.PartToolCall && p.Call != nil {
			out = append(out, tool.Call{ID: p.Call.ID, Name: p.Call.Name, Args: p.Call.Args})
		}
	}
	return out
}

func toSchemas(defs []prompt.ToolDef) []llm.ToolSchema {
	out := make([]llm.ToolSchema, 0, len(defs))
	for _, d := range defs {
		out = append(out, llm.ToolSchema{Name: d.Name, Description: d.Description, Parameters: d.Parameters})
	}
	return out
}

func must(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// setPhase advances the turn machine and mirrors the phase into the live
// state. An illegal transition is ignored: the loop's call order is the
// authority, and a wrong edge must not abort a turn that is otherwise fine.
func setPhase(s *session.Actor, machine *core.TurnMachine, to core.TurnPhase, step int) {
	if machine.Phase() == to {
		s.UpdateLive(func(l *session.LiveState) { l.Phase = to })
		return
	}
	if err := machine.Transition(to, step); err != nil {
		return
	}
	s.UpdateLive(func(l *session.LiveState) { l.Phase = to })
}

// settleLive empties the live tail once a step's message is durable. LiveState
// belongs to the step still streaming; leaving the finished text there would
// show it twice, once as the message and once below the tools that follow.
func settleLive(s *session.Actor) {
	s.UpdateLive(func(l *session.LiveState) { l.Text, l.Reasoning = "", "" })
}

// modeCell is the turn-local permission posture. Tool goroutines read it
// while the loop goroutine updates it after EnterPlanMode/ExitPlanMode, so it
// needs a lock even though a turn is otherwise single-threaded.
type modeCell struct {
	mu   sync.RWMutex
	mode policy.Mode
}

func (c *modeCell) Get() policy.Mode {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.mode
}

func (c *modeCell) Set(mode policy.Mode) {
	c.mu.Lock()
	c.mode = mode
	c.mu.Unlock()
}

// Compact performs a manual summary compaction for the actor. It implements
// the session's optional Compactor interface; a turn must not be running.
func (e *Engine) Compact(ctx context.Context, s *session.Actor) error {
	if e.deps.Summarize == nil {
		return errors.New("summary compaction is not configured")
	}
	history := s.Snapshot().History
	if len(history) < 2 {
		return errors.New("the conversation is too short to compact")
	}
	keep := e.deps.KeepResults + 4
	summary, err := prompt.Compact(ctx, history, keep, s.Seq(), e.deps.Summarize)
	if err != nil {
		return err
	}
	if strings.TrimSpace(summary.Text) == "" {
		return errors.New("the summarizer returned an empty summary")
	}
	restored := restoredReadFiles(history, keep, e.deps.Bounds.WorkspaceRoot)
	if err := s.Append(ctx, core.SessionEvent{
		Type: core.TypeCompactBoundary,
		Payload: must(core.CompactBoundaryData{
			UptoSeq: summary.UptoSeq, Summary: summary.Text,
		}),
	}); err != nil {
		return err
	}
	if e.deps.Hooks != nil {
		_ = e.deps.Hooks.Run(ctx, hook.PostCompact, hook.Input{Session: s.ID()})
	}
	if restored != "" {
		// Manual compaction has no turn to attach the reminder to; the event
		// still lands after the boundary and is visible to the next turn.
		return s.Append(ctx, core.SessionEvent{
			Type: core.TypeMessageReminder,
			Payload: must(core.MessageData{Message: core.Message{
				Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: restored}},
			}}),
		})
	}
	return nil
}

// restoredReadFiles re-attaches the newest full-file Reads that compaction
// dropped. Without this the model loses the exact text it had just inspected
// and spends steps re-reading. It is bounded by file count and bytes so a
// restore cannot immediately trigger another compaction.
func restoredReadFiles(history []core.Message, keep int, workspaceRoot string) string {
	if keep <= 0 || keep >= len(history) || workspaceRoot == "" {
		return ""
	}
	dropped := history[:len(history)-keep]
	type fileRef struct {
		path string
		at   int
	}
	seen := map[string]bool{}
	var refs []fileRef
	for i := len(dropped) - 1; i >= 0; i-- {
		for _, part := range dropped[i].Parts {
			if part.Kind != core.PartToolResult || part.Result == nil || len(part.Result.Display) == 0 {
				continue
			}
			var doc struct {
				Kind    string `json:"kind"`
				Path    string `json:"path"`
				Partial bool   `json:"partial"`
			}
			if json.Unmarshal(part.Result.Display, &doc) != nil || doc.Kind != "read" || doc.Partial || doc.Path == "" {
				continue
			}
			abs := doc.Path
			if !filepath.IsAbs(abs) {
				abs = filepath.Join(workspaceRoot, abs)
			}
			if seen[abs] {
				continue
			}
			seen[abs] = true
			refs = append(refs, fileRef{path: abs, at: i})
			if len(refs) >= 3 {
				break
			}
		}
		if len(refs) >= 3 {
			break
		}
	}
	if len(refs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# Restored files after compaction\n")
	b.WriteString("The conversation was compacted. These files you had read are re-attached because they are likely still relevant; do not re-read them unless they changed.\n")
	total := 0
	for _, ref := range refs {
		data, err := os.ReadFile(ref.path)
		if err != nil || looksBinary(data) {
			continue
		}
		if total+len(data) > 32<<10 {
			break
		}
		total += len(data)
		fmt.Fprintf(&b, "\n--- %s (%d bytes) ---\n", ref.path, len(data))
		b.Write(data)
		if len(data) == 0 || data[len(data)-1] != '\n' {
			b.WriteByte('\n')
		}
	}
	if total == 0 {
		return ""
	}
	return strings.TrimSpace(b.String())
}

// looksBinary rejects a NUL-containing file, which a restore must never put
// into the model context.
func looksBinary(data []byte) bool {
	for _, b := range data {
		if b == 0 {
			return true
		}
	}
	return false
}

// isLengthStop reports a provider stop caused by the output token limit.
func isLengthStop(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "length", "max_tokens", "max_output_tokens", "model_length":
		return true
	}
	return false
}

// mediaLoader reads a blob for a provider that must serialize image bytes.
func (e *Engine) mediaLoader() func(hash string) ([]byte, error) {
	if e.deps.Blobs == nil {
		return nil
	}
	return func(hash string) ([]byte, error) {
		reader, err := e.deps.Blobs.Open(context.Background(), hash)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return io.ReadAll(io.LimitReader(reader, 8<<20))
	}
}

// environment resolves the environment block once per turn.
func (e *Engine) environment() prompt.EnvInfo {
	if e.deps.Environment != nil {
		info := e.deps.Environment()
		if info.Cwd == "" {
			info.Cwd = e.deps.Bounds.WorkspaceRoot
		}
		if info.Model == "" {
			info.Model = e.deps.Model.ID
		}
		return info
	}
	return prompt.DetectEnvironment(e.deps.Bounds.WorkspaceRoot, e.deps.Model.ID)
}

func (e *Engine) now() time.Time {
	if e.deps.Now != nil {
		return e.deps.Now()
	}
	return time.Now()
}

// StripThinking removes reasoning parts from a message, for providers that
// reject their own older thinking blocks.
func StripThinking(m core.Message) core.Message {
	var parts []core.Part
	for _, p := range m.Parts {
		if p.Kind == core.PartReasoning {
			continue
		}
		parts = append(parts, p)
	}
	m.Parts = parts
	return m
}
