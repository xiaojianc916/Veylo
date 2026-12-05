package agent

import (
	"context"
	"errors"
	"strings"
	"sync"

	"poietica/internal/agent/compact"
	"poietica/internal/agent/core"
	"poietica/internal/agent/execution"
	"poietica/internal/agent/hooks"
	"poietica/internal/agent/model"
	"poietica/internal/agent/permission"
	"poietica/internal/agent/providers"
	"poietica/internal/agent/runtime"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

// runHost adapts one live run to the runtime.Host interface. It owns the live
// assistant message, persists completed messages, brokers approvals into the
// UI, and constructs the per-run executor and compactor.
type runHost struct {
	e     *Engine
	lr    *liveRun
	trace core.TraceID

	execOnce sync.Once
	exec     *execution.Executor

	compactOnce sync.Once
	compactor   *compact.Service
}

func newRunHost(e *Engine, lr *liveRun) *runHost {
	return &runHost{e: e, lr: lr, trace: core.NewTraceID()}
}

func (h *runHost) SessionID() string     { return h.lr.threadID }
func (h *runHost) RunID() string         { return h.lr.run.ID }
func (h *runHost) Thread() domain.Thread { return h.lr.thread }

func (h *runHost) Messages() ([]domain.Message, error) {
	return h.e.store.ListMessages(h.lr.threadID)
}

func (h *runHost) AppendMessage(m domain.Message) (domain.Message, error) {
	stored, err := h.e.store.AppendMessage(m)
	h.e.notify(h.lr.threadID)
	return stored, err
}

func (h *runHost) BeginAssistant(modelName string) {
	h.e.mu.Lock()
	h.lr.assistant = &domain.Message{
		ID: domain.NewID("ms"), ThreadID: h.lr.threadID, Role: domain.RoleAssistant,
		Status: domain.MessageStreaming, Model: modelName, CreatedAt: domain.Now(),
	}
	h.lr.toolIndex = map[int]*domain.ToolCall{}
	h.lr.status = domain.RunRunning
	h.e.mu.Unlock()
	h.e.notify(h.lr.threadID)
}

func (h *runHost) AppendText(text string) {
	if text == "" {
		return
	}
	h.e.mu.Lock()
	if h.lr.assistant != nil {
		parts := &h.lr.assistant.Parts
		if n := len(*parts); n > 0 && (*parts)[n-1].Kind == domain.PartText {
			(*parts)[n-1].Text += text
		} else {
			*parts = append(*parts, domain.Part{Kind: domain.PartText, Text: text})
		}
	}
	h.e.mu.Unlock()
	h.e.notify(h.lr.threadID)
}

func (h *runHost) AppendReasoning(text string) {
	if text == "" {
		return
	}
	h.e.mu.Lock()
	if h.lr.assistant != nil {
		parts := &h.lr.assistant.Parts
		if n := len(*parts); n > 0 && (*parts)[n-1].Kind == domain.PartReasoning {
			(*parts)[n-1].Text += text
		} else {
			*parts = append(*parts, domain.Part{Kind: domain.PartReasoning, Text: text})
		}
	}
	h.e.mu.Unlock()
	h.e.notify(h.lr.threadID)
}

func (h *runHost) StartToolCall(index int, id, name string) {
	if id == "" {
		id = domain.NewID("call")
	}
	call := &domain.ToolCall{ID: id, Name: name, Status: domain.ToolPending, Safety: h.e.toolSafety(name)}
	h.e.mu.Lock()
	if h.lr.assistant != nil {
		h.lr.assistant.Parts = append(h.lr.assistant.Parts, domain.ToolCallPart(*call))
		h.lr.toolIndex[index] = h.lr.assistant.Parts[len(h.lr.assistant.Parts)-1].ToolCall
	}
	h.e.mu.Unlock()
	h.e.notify(h.lr.threadID)
}

func (h *runHost) DeltaToolCall(index int, delta string) {
	if delta == "" {
		return
	}
	h.e.mu.Lock()
	if call := h.lr.toolIndex[index]; call != nil {
		call.Arguments += delta
	}
	h.e.mu.Unlock()
	h.e.notify(h.lr.threadID)
}

func (h *runHost) EndToolCall(index int, id, name, args string) {
	h.e.mu.Lock()
	call := h.lr.toolIndex[index]
	if call == nil {
		call = &domain.ToolCall{ID: id, Name: name, Status: domain.ToolPending, Safety: h.e.toolSafety(name)}
		if call.ID == "" {
			call.ID = domain.NewID("call")
		}
		h.lr.toolIndex[index] = call
		if h.lr.assistant != nil {
			h.lr.assistant.Parts = append(h.lr.assistant.Parts, domain.ToolCallPart(*call))
			h.lr.toolIndex[index] = h.lr.assistant.Parts[len(h.lr.assistant.Parts)-1].ToolCall
			call = h.lr.toolIndex[index]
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
	if call.ID == "" {
		call.ID = domain.NewID("call")
	}
	h.e.mu.Unlock()
	h.e.notify(h.lr.threadID)
}

func (h *runHost) FinishAssistant(status domain.MessageStatus) (domain.Message, error) {
	h.e.mu.Lock()
	asst := h.lr.assistant
	h.lr.assistant = nil
	h.lr.toolIndex = nil
	h.e.mu.Unlock()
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
		h.e.notify(h.lr.threadID)
		return domain.Message{}, nil
	}
	stored, err := h.e.store.AppendMessage(*asst)
	if err == nil {
		h.RecordEvent(core.EventAssistantMessage, core.MessagePayload{
			MessageID: stored.ID, Role: "assistant", Text: domain.Preview(stored.Text()),
			Parts: len(stored.Parts), Status: string(stored.Status), Model: stored.Model,
		})
	}
	h.e.notify(h.lr.threadID)
	return stored, err
}

func (h *runHost) UpdateToolCall(assistantID string, call *domain.ToolCall) {
	if call == nil {
		return
	}
	copied := *call
	h.e.updateToolCall(assistantID, &copied)
}

func (h *runHost) AppendToolResult(call *domain.ToolCall, text string) {
	h.e.appendToolResult(h.lr, call, text)
}

func (h *runHost) SetStatus(status domain.RunStatus) {
	h.e.mu.Lock()
	h.lr.status = status
	h.e.mu.Unlock()
	h.e.notify(h.lr.threadID)
}

func (h *runHost) Notify() { h.e.notify(h.lr.threadID) }

func (h *runHost) Model() (providers.Client, domain.Profile, error) {
	profile, err := h.e.profileFor(h.lr.thread)
	if err != nil {
		return nil, domain.Profile{}, err
	}
	client, err := h.e.newClient(profile)
	if err != nil {
		return nil, domain.Profile{}, err
	}
	return client, profile, nil
}

func (h *runHost) MaxTokens(profile domain.Profile) int { return h.e.maxTokens(profile) }

func (h *runHost) SystemPrompt() string { return h.e.buildSystemPrompt(h.lr.thread) }

func (h *runHost) Tools() []tools.Tool { return h.e.tools.List() }

func (h *runHost) Executor() *execution.Executor {
	h.execOnce.Do(func() {
		rules, _ := h.e.rules.List(h.lr.thread.Workspace)
		svc := permission.New(permission.Config{Rules: rules})
		broker := permission.FuncBroker{RequestFn: h.requestPermission}
		cfg := execution.DefaultConfig()
		cfg.ArtifactsDir = h.e.artifactsDir
		cfg.Project = h.lr.thread.Workspace
		cfg.DefaultTimeout = h.e.toolTimeout()
		if v, ok := h.e.store.GetSetting("agent.read_before_edit"); ok && strings.TrimSpace(v) == "1" {
			cfg.EnforceReadBeforeEdit = true
		}
		h.exec = execution.New(h.e.tools, svc, broker, h.hookRunner(), cfg)
		h.exec.ReadState = h.e.readStateFor(h.lr.threadID)
	})
	return h.exec
}

func (h *runHost) Compactor() *compact.Service {
	h.compactOnce.Do(func() {
		cfg := compact.DefaultConfig()
		resolver := model.Resolver{Source: h.e.store}
		profile, _, err := resolver.Resolve(model.RoleCompact, h.lr.thread.ProfileID)
		if err != nil {
			return
		}
		client, err := h.e.newClient(profile)
		if err != nil {
			return
		}
		h.compactor = compact.New(cfg, model.Summarizer{Client: client, Model: profile.Model, MaxTokens: 4096})
	})
	return h.compactor
}

func (h *runHost) ContextWindow() int { return h.e.settingInt(SettingContextBudget, 96000) }

func (h *runHost) MaxSteps() int { return h.e.maxSteps() }

func (h *runHost) RecordUsage(rec domain.UsageRecord) {
	rec.ThreadID = h.lr.threadID
	rec.RunID = h.lr.run.ID
	_ = h.e.store.RecordUsage(rec)
}

func (h *runHost) ConsumeSteer() bool {
	h.e.mu.Lock()
	steer := h.lr.steer
	id := h.lr.steerID
	h.lr.steer = false
	h.lr.steerID = ""
	h.e.mu.Unlock()
	if steer {
		h.RecordEvent(core.EventTurnSteerDrain, core.SteerPayload{PendingInputID: id, TurnID: h.lr.run.ID})
	}
	return steer
}

func (h *runHost) RecordEvent(typ core.EventType, payload any) {
	if h.e.sessions == nil {
		return
	}
	_, _ = h.e.sessions.Append(h.lr.threadID, h.lr.run.ID, h.trace, typ, payload)
}

// requestPermission bridges the executor's broker to the UI's approval card.
func (h *runHost) requestPermission(ctx context.Context, req permission.Request) (permission.Resolution, error) {
	approval, err := h.e.store.CreateApproval(domain.Approval{
		RunID: h.lr.run.ID, ThreadID: h.lr.threadID, ToolCallID: req.ToolCallID,
		ToolName: req.ToolName, Arguments: req.Input, Safety: h.e.toolSafety(req.ToolName),
		Status: domain.ApprovalPending, CreatedAt: domain.Now(),
	})
	if err != nil {
		return permission.Resolution{Decision: permission.Deny, Reason: err.Error()}, err
	}
	h.RecordEvent(core.EventPermissionRequested, core.PermissionRequestedPayload{
		RequestID: approval.ID, ToolCallID: req.ToolCallID, ToolName: req.ToolName,
		RiskLevel: req.RiskLevel, Reason: req.Reason, RuleID: req.RuleID,
		Input: req.Input, Mode: req.Mode, SideEffect: req.SideEffect,
	})
	h.e.mu.Lock()
	h.lr.pending = &approval
	h.lr.status = domain.RunWaitingApproval
	ch := h.lr.approveCh
	h.e.mu.Unlock()
	h.e.notify(h.lr.threadID)

	select {
	case status := <-ch:
		h.e.mu.Lock()
		h.lr.pending = nil
		h.lr.status = domain.RunRunning
		h.e.mu.Unlock()
		h.e.notify(h.lr.threadID)
		decision := "deny"
		if status == domain.ApprovalApproved {
			decision = "allow"
		}
		h.RecordEvent(core.EventPermissionResolved, core.PermissionResolvedPayload{
			RequestID: approval.ID, ToolCallID: req.ToolCallID, Decision: decision,
			ResolvedAtUnix: domain.Now().UnixMilli(),
		})
		if status == domain.ApprovalApproved {
			return permission.Resolution{Decision: permission.Allow}, nil
		}
		return permission.Resolution{Decision: permission.Deny, Reason: "denied by the user"}, nil
	case <-ctx.Done():
		h.e.mu.Lock()
		h.lr.pending = nil
		h.lr.status = domain.RunRunning
		h.e.mu.Unlock()
		_ = h.e.store.ResolveApproval(approval.ID, domain.ApprovalExpired, "run cancelled")
		h.RecordEvent(core.EventPermissionResolved, core.PermissionResolvedPayload{
			RequestID: approval.ID, ToolCallID: req.ToolCallID, Decision: "deny",
			Reason: "run cancelled", ResolvedAtUnix: domain.Now().UnixMilli(),
		})
		h.e.notify(h.lr.threadID)
		return permission.Resolution{Decision: permission.Deny, Reason: "run cancelled"}, ctx.Err()
	}
}

func (h *runHost) hookRunner() *hooks.Runner {
	r := hooks.NewRunner()
	r.Add(hooks.FuncHook{On: hooks.PreToolUse, Fn: func(ctx context.Context, in hooks.Input) (hooks.Result, error) {
		if h.e.hooks == nil {
			return hooks.Result{}, nil
		}
		res := h.e.hooks.BeforeTool(ctx, HookInfo{
			ThreadID: h.lr.threadID, RunID: h.lr.run.ID, CallID: in.ToolCallID,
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
				ThreadID: h.lr.threadID, RunID: h.lr.run.ID, CallID: in.ToolCallID,
				ToolName: in.ToolName, Arguments: in.Arguments, Safety: in.Safety,
			}, in.Result, runErr)
		}
		return hooks.Result{}, nil
	}
	r.Add(hooks.FuncHook{On: hooks.PostToolUse, Fn: after})
	r.Add(hooks.FuncHook{On: hooks.PostToolUseFailure, Fn: after})
	return r
}

var _ runtime.Host = (*runHost)(nil)
