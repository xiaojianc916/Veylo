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
	"strings"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/exec"
	"veylo/internal/agent/hook"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/session"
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
	// System and Static feed the prompt.
	System string
	Static []string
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
	history := s.Snapshot().History
	compactedOnce := false
	repeats := map[string]int{}

	for step := 0; ; step++ {
		if step >= e.deps.MaxSteps {
			return session.TurnResult{Status: "completed", Reason: "step_limit", Usage: usage, Model: modelName}, nil
		}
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
		static := e.deps.Static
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
		assembled := prompt.Assemble(prompt.Input{
			System: e.deps.System, Tools: e.toolDefs(toolSet), Static: static,
			History: history, Dynamic: e.dynamicReminders(s),
		})

		message, used, err := e.stream(ctx, s, step, assembled, modelName)
		if err != nil {
			usage = usage.Add(used)
			// A partial answer is preserved even when the turn fails or is
			// cancelled: losing what the model already said makes "continue"
			// impossible.
			if len(message.Parts) > 0 {
				message.Truncated = true
				if aerr := s.Append(ctx, core.SessionEvent{
					Type: core.TypeMessageAssistant, Turn: in.Turn, Step: step,
					Payload: must(core.MessageData{Message: message}),
				}); aerr != nil {
					return session.TurnResult{}, aerr
				}
			}
			if errors.Is(ctx.Err(), context.Canceled) {
				return session.TurnResult{Status: "cancelled", Usage: usage, Model: modelName}, nil
			}
			// Overflow: compact once and retry the same step.
			if llm.IsContextOverflow(err) && !compactedOnce {
				compactedOnce = true
				history = e.compactIfNeeded(ctx, s, history, in.Turn, step, true)
				step--
				continue
			}
			return session.TurnResult{
				Status: "failed", Reason: err.Error(), Code: errorCode(err),
				Usage: usage, Model: modelName,
			}, nil
		}
		usage = usage.Add(used)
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
			Payload: must(core.MessageData{Message: message}),
		}); err != nil {
			return session.TurnResult{}, err
		}

		calls := callsOf(message)
		if len(calls) == 0 {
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
					e.remind(ctx, s, in.Turn, step, reason)
					history = s.Snapshot().History
					continue
				}
			}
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
		e.deps.Exec.Run(ctx, exec.Request{
			Session: s.ID(), Turn: in.Turn, Step: step,
			Mode: mode, ToolSet: toolSet, Bounds: e.deps.Bounds,
			Rules: rules, Headless: false,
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
			},
		}, calls)
		if repeat != "" {
			_ = e.remind(ctx, s, in.Turn, step, fmt.Sprintf(
				"You have called %s three times with the same arguments. Check the result before calling it again.", repeat))
		}
		history = s.Snapshot().History
	}
}

func (e *Engine) stream(ctx context.Context, s *session.Actor, step int, assembled prompt.Prompt, model string) (core.Message, core.TokenUsage, error) {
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
	}
	if e.deps.Reasoning != nil {
		req.Reasoning = e.deps.Reasoning()
	}
	var stream llm.Stream
	err := llm.Retry(ctx, llm.RetryPolicy{MaxAttempts: 4, BaseDelay: 500 * time.Millisecond}, func(ctx context.Context) error {
		var err error
		stream, err = e.deps.Provider.Stream(ctx, req)
		return err
	})
	if err != nil {
		return core.Message{}, core.TokenUsage{}, err
	}
	defer stream.Close()

	message := core.Message{ID: string(core.NewCallID()), Role: core.RoleAssistant, CreatedAt: time.Now(), Model: e.deps.Model.ID}
	calls := llm.NewCalls()
	var usage core.TokenUsage
	contentSeen := false
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			if !contentSeen {
				return core.Message{}, usage, err
			}
			// A broken stream after content is not retried: repeating could
			// duplicate tool calls. Keep the text and fail the turn.
			message.Truncated = true
			message.Parts = append(message.Parts, core.Part{Kind: core.PartText, Text: "\n[stream interrupted]"})
			return message, usage, err
		}
		switch chunk.Kind {
		case llm.StreamText:
			contentSeen = true
			appendText(&message, core.PartText, chunk.Text)
			s.UpdateLive(func(l *session.LiveState) { l.Step = step; l.Text += chunk.Text })
		case llm.StreamReasoning:
			contentSeen = true
			if chunk.Opaque != nil {
				message.Parts = append(message.Parts, core.Part{Kind: core.PartReasoning, Opaque: chunk.Opaque})
				continue
			}
			appendText(&message, core.PartReasoning, chunk.Text)
			s.UpdateLive(func(l *session.LiveState) { l.Step = step; l.Reasoning += chunk.Text })
		case llm.StreamCall:
			contentSeen = true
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
			}
		}
	}
	for _, call := range calls.Complete() {
		cp := call
		message.Parts = append(message.Parts, core.Part{Kind: core.PartToolCall, Call: &cp})
	}
	// An empty stream is not a successful turn: without this the conversation
	// records a completed reply with no content, and the user sees nothing at
	// all — no text and no error — as if the message was never sent.
	if len(message.Parts) == 0 {
		return core.Message{}, usage, errors.New("the model returned an empty response")
	}
	return message, usage, nil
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
		summary, err := prompt.Compact(ctx, history, e.deps.KeepResults+4, s.Seq(), summarize)
		if err == nil && summary.Text != "" {
			_ = s.Append(ctx, core.SessionEvent{
				Type: core.TypeCompactBoundary, Turn: turn, Step: step,
				Payload: must(core.CompactBoundaryData{UptoSeq: summary.UptoSeq, Summary: summary.Text}),
			})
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
