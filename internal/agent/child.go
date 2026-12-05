package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"poietica/internal/agent/compact"
	agentcontext "poietica/internal/agent/context"
	"poietica/internal/agent/core"
	"poietica/internal/agent/execution"
	"poietica/internal/agent/hooks"
	"poietica/internal/agent/model"
	"poietica/internal/agent/permission"
	"poietica/internal/agent/providers"
	"poietica/internal/agent/runtime"
	"poietica/internal/agent/subagent"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

// childRunner executes a delegated agent through the same runtime as the main
// loop, but with its own host, tool policy, permission posture, and history.
type childRunner struct{ e *Engine }

func (r childRunner) Run(ctx context.Context, req subagent.RunRequest) (subagent.RunResult, error) {
	host := newChildHost(r.e, req)
	out := runtime.New(host).Run(ctx)
	result := subagent.RunResult{
		Text: host.lastAssistantText, Usage: out.Usage, ToolUses: host.toolUses,
	}
	if out.Status == domain.RunCompleted {
		return result, nil
	}
	if out.Status == domain.RunCancelled {
		return result, context.Canceled
	}
	result.Error = out.Error
	if result.Error == "" {
		result.Error = "subagent failed"
	}
	return result, errors.New(result.Error)
}

// childHost is an in-memory runtime host for a subagent. The child transcript
// is mirrored to the parent dock through Report; it does not create a sidebar
// thread.
type childHost struct {
	e   *Engine
	req subagent.RunRequest

	thread    domain.Thread
	messages  []domain.Message
	assistant *domain.Message
	toolIndex map[int]*domain.ToolCall
	trace     core.TraceID

	lastAssistantText string
	toolUses          int

	execOnce sync.Once
	exec     *execution.Executor

	compactOnce sync.Once
	compactor   *compact.Service
}

func newChildHost(e *Engine, req subagent.RunRequest) *childHost {
	trace := req.TraceID
	if trace == "" {
		trace = core.NewTraceID()
	}
	h := &childHost{
		e: e, req: req, trace: trace,
		thread: domain.Thread{
			ID: req.ChildSessionID, Workspace: req.Workspace, ProfileID: req.ProfileID,
			ApprovalMode: req.Mode, Mode: domain.ModeChat,
		},
	}
	h.messages = append(h.messages, domain.Message{
		ID: domain.NewID("ms"), ThreadID: req.ChildSessionID, Seq: 1,
		Role: domain.RoleUser, Parts: []domain.Part{domain.TextPart(req.Prompt)},
		Status: domain.MessageComplete, CreatedAt: domain.Now(),
	})
	return h
}

func (h *childHost) SessionID() string     { return h.req.ChildSessionID }
func (h *childHost) RunID() string         { return h.req.RunID + ":child" }
func (h *childHost) Thread() domain.Thread { return h.thread }

func (h *childHost) Messages() ([]domain.Message, error) {
	out := make([]domain.Message, len(h.messages))
	copy(out, h.messages)
	return out, nil
}

func (h *childHost) AppendMessage(m domain.Message) (domain.Message, error) {
	if m.ID == "" {
		m.ID = domain.NewID("ms")
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = domain.Now()
	}
	m.Seq = int64(len(h.messages) + 1)
	h.messages = append(h.messages, m)
	return m, nil
}

func (h *childHost) BeginAssistant(modelName string) {
	h.assistant = &domain.Message{
		ID: domain.NewID("ms"), ThreadID: h.req.ChildSessionID, Role: domain.RoleAssistant,
		Status: domain.MessageStreaming, Model: modelName, CreatedAt: domain.Now(),
	}
	h.toolIndex = map[int]*domain.ToolCall{}
}

func (h *childHost) AppendText(text string) {
	if text == "" || h.assistant == nil {
		return
	}
	parts := &h.assistant.Parts
	if n := len(*parts); n > 0 && (*parts)[n-1].Kind == domain.PartText {
		(*parts)[n-1].Text += text
	} else {
		*parts = append(*parts, domain.Part{Kind: domain.PartText, Text: text})
	}
}

func (h *childHost) AppendReasoning(text string) {
	if text == "" || h.assistant == nil {
		return
	}
	parts := &h.assistant.Parts
	if n := len(*parts); n > 0 && (*parts)[n-1].Kind == domain.PartReasoning {
		(*parts)[n-1].Text += text
	} else {
		*parts = append(*parts, domain.Part{Kind: domain.PartReasoning, Text: text})
	}
}

func (h *childHost) StartToolCall(index int, id, name string) {
	if id == "" {
		id = domain.NewID("call")
	}
	call := &domain.ToolCall{ID: id, Name: name, Status: domain.ToolPending, Safety: h.e.toolSafety(name)}
	if h.assistant != nil {
		h.assistant.Parts = append(h.assistant.Parts, domain.ToolCallPart(*call))
		h.toolIndex[index] = h.assistant.Parts[len(h.assistant.Parts)-1].ToolCall
	}
}

func (h *childHost) DeltaToolCall(index int, delta string) {
	if delta == "" {
		return
	}
	if call := h.toolIndex[index]; call != nil {
		call.Arguments += delta
	}
}

func (h *childHost) EndToolCall(index int, id, name, args string) {
	call := h.toolIndex[index]
	if call == nil {
		call = &domain.ToolCall{ID: id, Name: name, Status: domain.ToolPending, Safety: h.e.toolSafety(name)}
		if call.ID == "" {
			call.ID = domain.NewID("call")
		}
		h.toolIndex[index] = call
		if h.assistant != nil {
			h.assistant.Parts = append(h.assistant.Parts, domain.ToolCallPart(*call))
			h.toolIndex[index] = h.assistant.Parts[len(h.assistant.Parts)-1].ToolCall
			call = h.toolIndex[index]
		}
	}
	if id != "" {
		call.ID = id
	}
	if name != "" {
		call.Name = name
	}
	if args != "" {
		call.Arguments = args
	}
	if strings.TrimSpace(call.Arguments) == "" {
		call.Arguments = "{}"
	}
}

func (h *childHost) FinishAssistant(status domain.MessageStatus) (domain.Message, error) {
	asst := h.assistant
	h.assistant = nil
	h.toolIndex = nil
	if asst == nil {
		return domain.Message{}, nil
	}
	asst.Status = status
	for _, p := range asst.Parts {
		if p.ToolCall == nil {
			continue
		}
		if strings.TrimSpace(p.ToolCall.Arguments) == "" {
			p.ToolCall.Arguments = "{}"
		}
		if p.ToolCall.ID == "" {
			p.ToolCall.ID = domain.NewID("call")
		}
	}
	if len(asst.Parts) == 0 {
		return domain.Message{}, nil
	}
	stored, _ := h.AppendMessage(*asst)
	if text := stored.Text(); strings.TrimSpace(text) != "" {
		h.lastAssistantText = text
		h.report(subagent.Message{Role: "assistant", Text: text})
	}
	return stored, nil
}

func (h *childHost) UpdateToolCall(assistantID string, call *domain.ToolCall) {
	if call == nil {
		return
	}
	for i := range h.messages {
		if h.messages[i].ID != assistantID {
			continue
		}
		for j, p := range h.messages[i].Parts {
			if p.ToolCall != nil && p.ToolCall.ID == call.ID {
				copied := *call
				h.messages[i].Parts[j].ToolCall = &copied
			}
		}
	}
}

func (h *childHost) AppendToolResult(call *domain.ToolCall, text string) {
	if call == nil {
		return
	}
	h.toolUses++
	_, _ = h.AppendMessage(domain.Message{
		ThreadID: h.req.ChildSessionID, Role: domain.RoleTool,
		Parts: []domain.Part{{
			Kind: domain.PartToolResult, Text: limitText(text, 16<<10),
			ToolCallID: call.ID, ToolName: call.Name,
		}},
		Status: domain.MessageComplete,
	})
	status := "done"
	if call.Status == domain.ToolError {
		status = "error"
	}
	if call.Status == domain.ToolDenied {
		status = "denied"
	}
	h.report(subagent.Message{Role: "tool", Text: limitText(text, 8<<10), Tool: call.Name, CallID: call.ID, Status: status})
	if h.req.Progress != nil {
		h.req.Progress()
	}
}

func (h *childHost) SetStatus(domain.RunStatus) {}
func (h *childHost) Notify()                    {}

func (h *childHost) Model() (providers.Client, domain.Profile, error) {
	profile, err := h.profile()
	if err != nil {
		return nil, domain.Profile{}, err
	}
	client, err := h.e.newClient(profile)
	return client, profile, err
}

func (h *childHost) profile() (domain.Profile, error) {
	profileID := h.req.ProfileID
	if id, ok := h.e.store.GetSetting("model_role.subagent"); ok && strings.TrimSpace(id) != "" {
		profileID = strings.TrimSpace(id)
	}
	return h.e.profileFor(domain.Thread{ProfileID: profileID})
}

func (h *childHost) MaxTokens(profile domain.Profile) int { return h.e.maxTokens(profile) }

func (h *childHost) SystemPrompt() string {
	profile, _ := h.profile()
	env := h.e.envFor(h.req.Workspace)
	env.Model = profile.Model
	cfg := agentcontext.Config{
		Workspace: h.req.Workspace, Model: profile.Model,
		ApprovalMode: string(h.req.Mode), Date: time.Now(),
		Env:      env,
		Subagent: h.req.Definition.SystemPrompt,
		SubagentNotes: "You are a delegated subagent. Work on the task you were given. " +
			"Do not ask the user questions and do not spawn another subagent. " +
			"Report concrete results, file paths, and anything left undone.",
		ContextWindow: h.e.settingInt(SettingContextBudget, 96000),
	}
	if h.req.Definition.InjectAgentsMD {
		cfg.Instructions = agentcontext.ResolveInstructions(h.req.Workspace, 0)
	}
	if h.e.skills != nil {
		_, _ = h.e.skills.LoadWorkspace(h.req.Workspace)
		cfg.Skills = h.e.skills.Listing()
	}
	res := agentcontext.New(cfg).Build()
	if res.MetaUser != "" {
		return res.System + "\n\n" + res.MetaUser
	}
	return res.System
}

func (h *childHost) Tools() []tools.Tool {
	policy := subagent.NewPolicy(h.req.Definition)
	return policy.Filter(h.e.tools.List())
}

func (h *childHost) Executor() *execution.Executor {
	h.execOnce.Do(func() {
		policy := subagent.NewPolicy(h.req.Definition)
		allowed := map[string]bool{}
		for _, t := range policy.Filter(h.e.tools.List()) {
			allowed[t.Name] = true
		}
		rules, _ := h.e.rules.List(h.req.Workspace)
		svc := permission.New(permission.Config{Rules: rules})
		var broker permission.BrokerPort = permission.DenyAll{}
		if !h.req.Background {
			broker = childBroker{e: h.e, parentThreadID: h.req.ParentThreadID}
		}
		cfg := execution.DefaultConfig()
		cfg.ArtifactsDir = h.e.artifactsDir
		cfg.Project = h.req.Workspace
		cfg.DefaultTimeout = h.e.toolTimeout()
		cfg.AllowedTools = allowed
		h.exec = execution.New(h.e.tools, svc, broker, h.hookRunner(), cfg)
	})
	return h.exec
}

func (h *childHost) Compactor() *compact.Service {
	h.compactOnce.Do(func() {
		profile, err := h.profile()
		if err != nil {
			return
		}
		client, err := h.e.newClient(profile)
		if err != nil {
			return
		}
		h.compactor = compact.New(compact.DefaultConfig(), model.Summarizer{Client: client, Model: profile.Model, MaxTokens: 4096})
	})
	return h.compactor
}

func (h *childHost) ContextWindow() int { return h.e.settingInt(SettingContextBudget, 96000) }

func (h *childHost) MaxSteps() int {
	if h.req.Definition.MaxTurns > 0 {
		return h.req.Definition.MaxTurns
	}
	return 10
}

func (h *childHost) RecordUsage(rec domain.UsageRecord) {
	rec.ThreadID = h.req.ParentThreadID
	rec.RunID = h.req.RunID
	_ = h.e.store.RecordUsage(rec)
}

func (h *childHost) ConsumeSteer() bool {
	if h.e.subagentsMgr == nil {
		return false
	}
	pending := h.e.subagentsMgr.DrainSteering(h.req.AgentID)
	if len(pending) == 0 {
		return false
	}
	for _, text := range pending {
		_, _ = h.AppendMessage(domain.Message{
			ThreadID: h.req.ChildSessionID, Role: domain.RoleUser,
			Parts: []domain.Part{domain.TextPart(text)}, Status: domain.MessageComplete,
		})
	}
	return true
}

func (h *childHost) RecordEvent(typ core.EventType, payload any) {
	if h.e.sessions == nil {
		return
	}
	_, _ = h.e.sessions.Append(h.req.ParentThreadID, h.req.RunID, h.trace, typ, payload)
}

func (h *childHost) report(msg subagent.Message) {
	if h.req.Report != nil {
		h.req.Report(msg)
	}
}

func (h *childHost) hookRunner() *hooks.Runner {
	r := hooks.NewRunner()
	r.Add(hooks.FuncHook{On: hooks.PreToolUse, Fn: func(ctx context.Context, in hooks.Input) (hooks.Result, error) {
		if h.e.hooks == nil {
			return hooks.Result{}, nil
		}
		res := h.e.hooks.BeforeTool(ctx, HookInfo{
			ThreadID: h.req.ParentThreadID, RunID: h.req.RunID, CallID: in.ToolCallID,
			ToolName: in.ToolName, Arguments: in.Arguments, Safety: in.Safety,
		})
		out := hooks.Result{ModifiedInput: res.Arguments, Reason: res.Reason}
		if res.Deny {
			out.Decision = hooks.DecisionDeny
		}
		return out, nil
	}})
	after := func(ctx context.Context, in hooks.Input) (hooks.Result, error) {
		if h.e.hooks != nil {
			var runErr error
			if in.Error != "" {
				runErr = errors.New(in.Error)
			}
			h.e.hooks.AfterTool(ctx, HookInfo{
				ThreadID: h.req.ParentThreadID, RunID: h.req.RunID, CallID: in.ToolCallID,
				ToolName: in.ToolName, Arguments: in.Arguments, Safety: in.Safety,
			}, in.Result, runErr)
		}
		return hooks.Result{}, nil
	}
	r.Add(hooks.FuncHook{On: hooks.PostToolUse, Fn: after})
	r.Add(hooks.FuncHook{On: hooks.PostToolUseFailure, Fn: after})
	return r
}

// childBroker proxies a child's approval to the parent's live approval card.
// A background child, or one whose parent turn has ended, fails closed.
type childBroker struct {
	e              *Engine
	parentThreadID string
}

func (b childBroker) Request(ctx context.Context, req permission.Request) (permission.Resolution, error) {
	b.e.mu.Lock()
	lr := b.e.runs[b.parentThreadID]
	b.e.mu.Unlock()
	if lr == nil {
		return permission.DenyAll{}.Request(ctx, req)
	}
	return newRunHost(b.e, lr).requestPermission(ctx, req)
}

func (b childBroker) Pending() []permission.Request { return nil }

var _ runtime.Host = (*childHost)(nil)

func limitText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "\n… truncated"
}
