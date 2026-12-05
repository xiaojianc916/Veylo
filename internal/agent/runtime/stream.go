package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/execution"
	"poietica/internal/agent/providers"
	"poietica/internal/domain"
)

// consume reads one model stream into the live assistant message. Tool-call
// fragments are assembled by index; the host keeps the part pointers stable.
func (r *Runtime) consume(stream <-chan providers.Event) (domain.Usage, error) {
	var usage domain.Usage
	for ev := range stream {
		switch ev.Type {
		case providers.EventText:
			if r.turn != nil {
				_ = r.turn.Streaming()
				r.turn.AddStreamingContent(ev.Text)
			}
			r.Host.AppendText(ev.Text)
		case providers.EventReasoning:
			if r.turn != nil {
				_ = r.turn.Streaming()
				r.turn.AddReasoningContent(ev.Text)
			}
			r.Host.AppendReasoning(ev.Text)
		case providers.EventToolCallStart:
			if r.turn != nil {
				_ = r.turn.Streaming()
			}
			r.Host.StartToolCall(ev.Index, ev.ID, ev.Name)
		case providers.EventToolCallDelta:
			r.Host.DeltaToolCall(ev.Index, ev.ArgumentsDelta)
		case providers.EventToolCallEnd:
			r.Host.EndToolCall(ev.Index, ev.ID, ev.Name, ev.ArgumentsDelta)
		case providers.EventUsage:
			if ev.Usage != nil {
				if ev.Usage.Input > usage.Input {
					usage.Input = ev.Usage.Input
				}
				if ev.Usage.Output > usage.Output {
					usage.Output = ev.Usage.Output
				}
			}
		case providers.EventError:
			return usage, ev.Err
		case providers.EventDone:
			return usage, nil
		}
	}
	return usage, nil
}

// runTools schedules and executes the model's tool calls, then injects one
// tool result message per call. Every call receives a result, even after a
// denial or cancellation, so the next request has a valid message chain.
func (r *Runtime) runTools(ctx context.Context, sessionID, turnID string, traceID core.TraceID, stored domain.Message, calls []*domain.ToolCall) error {
	thread := r.Host.Thread()
	exec := r.Host.Executor()
	if exec == nil {
		return fmt.Errorf("tool executor is not configured")
	}
	reqs := make([]execution.Request, 0, len(calls))
	for _, call := range calls {
		reqs = append(reqs, execution.Request{
			SessionID: sessionID, TurnID: turnID, TraceID: traceID,
			CallID: call.ID, ToolName: call.Name, Arguments: call.Arguments,
			Workspace: thread.Workspace, ProfileID: thread.ProfileID,
			RunID: r.Host.RunID(), Mode: string(thread.ApprovalMode),
		})
	}
	schedule := exec.Schedule(reqs)
	if r.turn != nil {
		exec.OnPermissionWait = func() {
			_ = r.turn.RequestPermission(core.PermissionRequestState{
				RequestID: "runtime", ToolName: "permission", RiskLevel: "medium", RequestedAt: time.Now(),
			})
		}
		exec.OnPermissionResolved = func() {
			r.turn.ResolvePermission(core.PermissionResultState{
				RequestID: "runtime", Decision: "allow", ResolvedAt: time.Now(),
			})
		}
	}
	if r.turn != nil {
		states := make([]core.ToolCallState, 0, len(calls))
		for _, call := range calls {
			states = append(states, core.ToolCallState{ID: call.ID, Name: call.Name, Input: call.Arguments, Status: core.ToolScheduled})
		}
		_ = r.turn.ScheduleTools(states, schedule.ScheduleState())
		_ = r.turn.StartToolExecution()
	}
	for _, item := range schedule.Items {
		r.Host.RecordEvent(core.EventToolScheduled, core.ToolScheduledPayload{
			ToolCallID: item.ToolCallID, ToolName: item.ToolName,
			Dependencies: item.Dependencies, ParallelGroup: item.Group,
			CanRunParallel: item.CanRunParallel,
			ExecutionOrder: schedule.ExecutionOrder, ParallelGroups: schedule.ParallelGroups,
		})
	}
	for _, call := range calls {
		call.Status = domain.ToolRunning
		r.Host.UpdateToolCall(stored.ID, call)
		r.Host.RecordEvent(core.EventToolStarted, core.ToolStartedPayload{
			ToolCallID: call.ID, ToolName: call.Name, Risk: string(call.Safety),
		})
	}
	results := exec.ExecuteSchedule(ctx, reqs, schedule)

	byID := make(map[string]*domain.ToolCall, len(calls))
	for _, call := range calls {
		byID[call.ID] = call
	}
	for _, result := range results {
		call := byID[result.CallID]
		if call == nil {
			continue
		}
		call.DurationMS = result.DurationMS
		call.Safety = domain.Safety(result.Safety)
		switch {
		case result.Denied:
			call.Status = domain.ToolDenied
			call.Error = result.Error
			call.Result = result.Output
			r.Host.RecordEvent(core.EventPermissionDenied, core.PermissionDeniedPayload{
				ToolCallID: call.ID, ToolName: call.Name, Reason: result.Error, RuleID: result.RuleID,
			})
		case result.Success:
			call.Status = domain.ToolDone
			call.Result = result.Output
			call.Error = ""
		default:
			call.Status = domain.ToolError
			call.Error = result.Error
			call.Result = result.Output
		}
		r.Host.UpdateToolCall(stored.ID, call)
		if r.turn != nil {
			r.turn.CompleteTool(call.ID, core.ToolResultState{Success: result.Success, Content: result.Output, Error: result.Error})
		}
		text := result.Output
		if text == "" {
			if result.Success {
				text = "(no output)"
			} else {
				text = "Error: " + result.Error
			}
		}
		r.Host.AppendToolResult(call, text)
		if result.Success {
			r.Host.RecordEvent(core.EventToolResult, core.ToolResultPayload{
				ToolCallID: call.ID, ToolName: call.Name, Success: true,
				Content: result.Output, Display: result.Display, ArtifactPath: result.ArtifactPath,
				DurationMS: result.DurationMS, OutputSize: len(result.Output), Truncated: result.Truncated,
			})
		} else {
			r.Host.RecordEvent(core.EventToolError, core.ToolErrorPayload{
				ToolCallID: call.ID, ToolName: call.Name,
				Error:      core.ErrorPayload{Type: string(core.ErrToolExecution), Message: result.Error},
				DurationMS: result.DurationMS,
			})
		}
	}
	if r.turn != nil {
		_ = r.turn.AggregateResults()
	}
	r.Host.RecordEvent(core.EventToolBatchDone, core.ToolBatchPayload{GroupIndex: 0})
	return nil
}

// PreviewToolResult bounds a result for the live UI. The full content is
// already persisted; this is only for the immediate snapshot.
func PreviewToolResult(s string, max int) string {
	if max <= 0 {
		max = 2000
	}
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "\n… truncated"
}
