package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"poietica/internal/agent/providers"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

// runLoop is one user turn: stream a reply, run requested tools, repeat until
// the model stops asking for tools or the step budget is spent.
func (e *Engine) runLoop(ctx context.Context, lr *liveRun) {
	if _, err := e.store.CreateRun(lr.run); err != nil {
		e.finish(lr, domain.RunFailed, "could not record the run: "+err.Error())
		return
	}
	profile, err := e.profileFor(lr.thread)
	if err != nil {
		e.fail(lr, fmt.Errorf("no model profile: %w", err))
		return
	}
	client, err := e.newClient(profile)
	if err != nil {
		e.fail(lr, err)
		return
	}

	maxSteps := e.maxSteps()
	for step := 0; ; step++ {
		if ctx.Err() != nil {
			e.finish(lr, domain.RunCancelled, "Stopped")
			return
		}
		if maxSteps > 0 && step >= maxSteps {
			e.fail(lr, fmt.Errorf("turn reached its safety limit of %d model rounds; raise it in Settings → Agent", maxSteps))
			return
		}
		lr.run.Steps = step + 1
		// Listing and clearing the steer flag under one lock closes the race
		// where a steer message is stored after the list but before the clear:
		// the sender sets the flag only after appending, so either this request
		// sees the message, or the next round does.
		e.mu.Lock()
		msgs, err := e.store.ListMessages(lr.threadID)
		lr.steer = false
		e.mu.Unlock()
		if err != nil {
			e.fail(lr, err)
			return
		}
		req := providers.Request{
			Model:       profile.Model,
			System:      e.buildSystemPrompt(lr.thread),
			Messages:    e.compactForRequest(msgs),
			Tools:       e.providerTools(),
			MaxTokens:   e.maxTokens(profile),
			Temperature: profile.Temperature,
		}
		stream, err := providers.StreamWithRetry(ctx, client, req)
		if err != nil {
			if ctx.Err() != nil {
				e.finish(lr, domain.RunCancelled, "Stopped")
			} else {
				e.fail(lr, fmt.Errorf("model request: %w", err))
			}
			return
		}

		stepUsage, assistantID, calls, streamErr := e.consume(ctx, lr, stream, profile.Model)
		lr.usage.Input += stepUsage.Input
		lr.usage.Output += stepUsage.Output
		if stepUsage.Input > 0 || stepUsage.Output > 0 {
			_ = e.store.RecordUsage(domain.UsageRecord{
				ThreadID:  lr.threadID,
				RunID:     lr.run.ID,
				ProfileID: profile.ID,
				Model:     profile.Model,
				Usage:     stepUsage,
				CreatedAt: domain.Now(),
			})
		}
		if streamErr != nil {
			if ctx.Err() != nil {
				e.finish(lr, domain.RunCancelled, "Stopped")
			} else {
				e.fail(lr, streamErr)
			}
			return
		}
		if assistantID == "" {
			e.fail(lr, errors.New("the model returned an empty response"))
			return
		}
		if len(calls) == 0 {
			e.mu.Lock()
			steer := lr.steer
			e.mu.Unlock()
			if !steer {
				e.finish(lr, domain.RunCompleted, "")
				return
			}
			continue
		}
		for _, call := range calls {
			if ctx.Err() != nil {
				e.finish(lr, domain.RunCancelled, "Stopped")
				return
			}
			e.runTool(ctx, lr, assistantID, call)
		}
	}
}

// consume reads a stream into lr.assistant, persists that assistant message,
// and returns the tool calls the model requested.
func (e *Engine) consume(ctx context.Context, lr *liveRun, stream <-chan providers.Event, model string) (domain.Usage, string, []*domain.ToolCall, error) {
	e.mu.Lock()
	lr.assistant = &domain.Message{
		ID:        domain.NewID("ms"),
		ThreadID:  lr.threadID,
		Role:      domain.RoleAssistant,
		Status:    domain.MessageStreaming,
		Model:     model,
		CreatedAt: domain.Now(),
	}
	lr.status = domain.RunRunning
	e.mu.Unlock()
	e.notify(lr.threadID)

	var stepUsage domain.Usage
	byIndex := map[int]*domain.ToolCall{}
	var streamErr error

loop:
	for ev := range stream {
		switch ev.Type {
		case providers.EventText:
			e.appendPart(lr, domain.PartText, ev.Text)
		case providers.EventReasoning:
			e.appendPart(lr, domain.PartReasoning, ev.Text)
		case providers.EventToolCallStart:
			e.startToolCall(lr, byIndex, ev)
		case providers.EventToolCallDelta:
			e.deltaToolCall(lr, byIndex, ev)
		case providers.EventToolCallEnd:
			e.endToolCall(lr, byIndex, ev)
		case providers.EventUsage:
			if ev.Usage != nil {
				if ev.Usage.Input > stepUsage.Input {
					stepUsage.Input = ev.Usage.Input
				}
				if ev.Usage.Output > stepUsage.Output {
					stepUsage.Output = ev.Usage.Output
				}
			}
		case providers.EventError:
			streamErr = ev.Err
			break loop
		case providers.EventDone:
			break loop
		}
	}

	e.mu.Lock()
	asst := lr.assistant
	lr.assistant = nil
	e.mu.Unlock()

	if asst == nil {
		return stepUsage, "", nil, streamErr
	}
	switch {
	case streamErr != nil:
		asst.Status = domain.MessageError
	case ctx.Err() != nil:
		asst.Status = domain.MessageCancelled
	default:
		asst.Status = domain.MessageComplete
	}
	// Fill calls that never got an explicit end event.
	for _, p := range asst.Parts {
		if p.ToolCall != nil {
			if p.ToolCall.Arguments == "" {
				p.ToolCall.Arguments = "{}"
			}
			if p.ToolCall.ID == "" {
				p.ToolCall.ID = domain.NewID("call")
			}
		}
	}
	if len(asst.Parts) == 0 {
		e.notify(lr.threadID)
		return stepUsage, "", nil, streamErr
	}
	stored, err := e.store.AppendMessage(*asst)
	if err != nil {
		e.notify(lr.threadID)
		return stepUsage, "", nil, err
	}
	e.notify(lr.threadID)
	calls := stored.ToolCalls()
	return stepUsage, stored.ID, calls, streamErr
}

func (e *Engine) appendPart(lr *liveRun, kind domain.PartKind, text string) {
	if text == "" {
		return
	}
	e.mu.Lock()
	if lr.assistant != nil {
		parts := &lr.assistant.Parts
		if n := len(*parts); n > 0 && (*parts)[n-1].Kind == kind {
			(*parts)[n-1].Text += text
		} else {
			*parts = append(*parts, domain.Part{Kind: kind, Text: text})
		}
	}
	e.mu.Unlock()
	e.notify(lr.threadID)
}

func (e *Engine) startToolCall(lr *liveRun, byIndex map[int]*domain.ToolCall, ev providers.Event) {
	call := &domain.ToolCall{
		ID:     ev.ID,
		Name:   ev.Name,
		Status: domain.ToolPending,
		Safety: e.toolSafety(ev.Name),
	}
	byIndex[ev.Index] = call
	e.mu.Lock()
	if lr.assistant != nil {
		lr.assistant.Parts = append(lr.assistant.Parts, domain.ToolCallPart(*call))
		// Keep the map's pointer tied to the stored part.
		byIndex[ev.Index] = lr.assistant.Parts[len(lr.assistant.Parts)-1].ToolCall
	}
	e.mu.Unlock()
	e.notify(lr.threadID)
}

func (e *Engine) deltaToolCall(lr *liveRun, byIndex map[int]*domain.ToolCall, ev providers.Event) {
	if ev.ArgumentsDelta == "" {
		return
	}
	e.mu.Lock()
	if call := byIndex[ev.Index]; call != nil {
		call.Arguments += ev.ArgumentsDelta
	}
	e.mu.Unlock()
	e.notify(lr.threadID)
}

func (e *Engine) endToolCall(lr *liveRun, byIndex map[int]*domain.ToolCall, ev providers.Event) {
	e.mu.Lock()
	call := byIndex[ev.Index]
	if call == nil {
		call = &domain.ToolCall{ID: ev.ID, Name: ev.Name, Status: domain.ToolPending}
		call.Safety = e.toolSafety(call.Name)
		byIndex[ev.Index] = call
		if lr.assistant != nil {
			lr.assistant.Parts = append(lr.assistant.Parts, domain.ToolCallPart(*call))
			byIndex[ev.Index] = lr.assistant.Parts[len(lr.assistant.Parts)-1].ToolCall
		}
	}
	if ev.ID != "" {
		call.ID = ev.ID
	}
	if ev.Name != "" {
		call.Name = ev.Name
	}
	if ev.ArgumentsDelta != "" {
		call.Arguments = ev.ArgumentsDelta
	}
	if call.Arguments == "" {
		call.Arguments = "{}"
	}
	if call.ID == "" {
		call.ID = domain.NewID("call")
	}
	e.mu.Unlock()
	e.notify(lr.threadID)
}

// runTool executes one requested tool, including ZCode-style metadata,
// hooks, permission policy and approval.
func (e *Engine) runTool(ctx context.Context, lr *liveRun, assistantID string, call *domain.ToolCall) {
	tool, known := e.tools.Get(call.Name)
	if !known {
		call.Safety = domain.SafetyWrite
		call.Status = domain.ToolError
		call.Error = "unknown tool " + call.Name
		e.updateToolCall(assistantID, call)
		e.appendToolResult(lr, call, "Error: unknown tool "+call.Name)
		return
	}
	call.Safety = tool.Safety
	call.Status = domain.ToolRunning
	e.updateToolCall(assistantID, call)

	refuse := func(reason string) {
		call.Status = domain.ToolDenied
		call.Error = reason
		call.DurationMS = 0
		e.updateToolCall(assistantID, call)
		e.appendToolResult(lr, call, "Permission denied: "+reason)
	}

	info := HookInfo{
		ThreadID: lr.threadID, RunID: lr.run.ID, CallID: call.ID,
		ToolName: call.Name, Arguments: call.Arguments, Safety: tool.Safety,
	}
	if e.hooks != nil {
		hook := e.hooks.BeforeTool(ctx, info)
		if hook.Deny {
			refuse("blocked by a tool hook: " + hook.Reason)
			return
		}
		if hook.Arguments != "" && hook.Arguments != call.Arguments {
			call.Arguments = hook.Arguments
			e.updateToolCall(assistantID, call)
			info.Arguments = hook.Arguments
		}
	}

	decision := Decide(lr.thread.ApprovalMode, tool, json.RawMessage(call.Arguments))
	switch decision.Behavior {
	case BehaviorDeny:
		refuse(decision.Reason)
		return
	case BehaviorAsk:
		status, err := e.requestApproval(ctx, lr, assistantID, call)
		if err != nil {
			call.Status = domain.ToolError
			call.Error = "run cancelled while waiting for approval"
			e.updateToolCall(assistantID, call)
			e.appendToolResult(lr, call, "The run was cancelled before approval.")
			return
		}
		if status != domain.ApprovalApproved {
			call.Status = domain.ToolDenied
			call.Error = "denied by the user"
			e.updateToolCall(assistantID, call)
			e.appendToolResult(lr, call, "The user denied permission to run this tool.")
			return
		}
	}

	timeout := tool.Timeout
	if timeout <= 0 {
		timeout = e.toolTimeout()
	}
	start := time.Now()
	tctx, cancel := context.WithTimeout(ctx, timeout)
	env := e.toolEnv(lr.thread, lr.run.ID)
	env.CallID = call.ID
	result, err := e.tools.Execute(tctx, call.Name, json.RawMessage(call.Arguments), env)
	cancel()
	call.DurationMS = time.Since(start).Milliseconds()
	result = e.settleOutput(tool, call, result)

	if e.hooks != nil {
		e.hooks.AfterTool(ctx, info, result, err)
	}
	if err != nil {
		call.Status = domain.ToolError
		call.Error = err.Error()
		call.Result = result
		e.updateToolCall(assistantID, call)
		e.appendToolResult(lr, call, "Error: "+err.Error()+"\n"+result)
		return
	}
	call.Status = domain.ToolDone
	call.Result = result
	call.Error = ""
	e.updateToolCall(assistantID, call)
	e.appendToolResult(lr, call, call.Result)
}

// settleOutput bounds what the model sees. ZCode saves oversized tool output
// to an artifact instead of replaying it into context.
func (e *Engine) settleOutput(tool tools.Tool, call *domain.ToolCall, result string) string {
	maxOut := tool.MaxOutput
	if maxOut <= 0 {
		maxOut = 48 << 10
	}
	if len(result) <= maxOut {
		return result
	}
	preview := limit(result, maxOut)
	if e.artifactsDir == "" {
		return preview
	}
	if err := os.MkdirAll(e.artifactsDir, 0o755); err != nil {
		return preview
	}
	name := safeFile(call.ID) + ".txt"
	path := filepath.Join(e.artifactsDir, name)
	if err := os.WriteFile(path, []byte(result), 0o644); err != nil {
		return preview
	}
	return preview + "\n… full output saved to " + path
}

func safeFile(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return '-'
	}, s)
	if s == "" {
		s = "output"
	}
	return s
}

// requestApproval shows a permission request and waits for the user.
func (e *Engine) requestApproval(ctx context.Context, lr *liveRun, assistantID string, call *domain.ToolCall) (domain.ApprovalStatus, error) {
	a, err := e.store.CreateApproval(domain.Approval{
		RunID:      lr.run.ID,
		ThreadID:   lr.threadID,
		ToolCallID: call.ID,
		ToolName:   call.Name,
		Arguments:  call.Arguments,
		Safety:     call.Safety,
		Status:     domain.ApprovalPending,
		CreatedAt:  domain.Now(),
	})
	if err != nil {
		return domain.ApprovalDenied, err
	}
	call.Status = domain.ToolWaitingApproval
	e.updateToolCall(assistantID, call)

	e.mu.Lock()
	lr.pending = &a
	lr.status = domain.RunWaitingApproval
	ch := lr.approveCh
	e.mu.Unlock()
	e.notify(lr.threadID)

	select {
	case st := <-ch:
		e.mu.Lock()
		lr.status = domain.RunRunning
		e.mu.Unlock()
		e.notify(lr.threadID)
		call.Status = domain.ToolRunning
		e.updateToolCall(assistantID, call)
		return st, nil
	case <-ctx.Done():
		e.mu.Lock()
		lr.pending = nil
		lr.status = domain.RunRunning
		e.mu.Unlock()
		_ = e.store.ResolveApproval(a.ID, domain.ApprovalExpired, "run cancelled")
		return domain.ApprovalExpired, ctx.Err()
	}
}

// updateToolCall updates a tool call status on a stored assistant message.
func (e *Engine) updateToolCall(assistantID string, call *domain.ToolCall) {
	msg, err := e.store.GetMessage(assistantID)
	if err != nil {
		return
	}
	for _, p := range msg.Parts {
		if p.ToolCall != nil && p.ToolCall.ID == call.ID {
			copied := *call
			*p.ToolCall = copied
		}
	}
	_ = e.store.UpdateMessage(msg)
	e.notify(msg.ThreadID)
}

// appendToolResult adds the model-visible tool output message.
func (e *Engine) appendToolResult(lr *liveRun, call *domain.ToolCall, text string) {
	text = limit(text, 60_000)
	_, _ = e.store.AppendMessage(domain.Message{
		ThreadID: lr.threadID,
		Role:     domain.RoleTool,
		Parts: []domain.Part{{
			Kind:       domain.PartToolResult,
			Text:       text,
			ToolCallID: call.ID,
			ToolName:   call.Name,
		}},
		Status: domain.MessageComplete,
	})
	e.notify(lr.threadID)
}

// fail records an error message and closes the run.
func (e *Engine) fail(lr *liveRun, err error) {
	if err == nil {
		err = errors.New("unknown error")
	}
	_, _ = e.store.AppendMessage(domain.Message{
		ThreadID: lr.threadID,
		Role:     domain.RoleAssistant,
		Parts:    []domain.Part{{Kind: domain.PartError, Text: err.Error()}},
		Status:   domain.MessageError,
	})
	e.finish(lr, domain.RunFailed, err.Error())
}

func limit(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "\n… truncated"
}
