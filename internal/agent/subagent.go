package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/subagent"
	"poietica/internal/agent/tasks"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

// taskTool is ZCode's Agent tool: a delegated agent with its own definition,
// tool policy, session, and runtime. It can run in the foreground (returning a
// report) or in the background (returning an async handle and notifying the
// parent when it finishes).
func (e *Engine) taskTool() tools.Tool {
	return tools.Tool{
		Name: "agent_task",
		Description: "Delegate a self-contained task to a subagent. " +
			"Explore is read-only investigation; general-purpose can also edit. " +
			"The subagent has its own transcript and returns a concise report. " +
			"Use it for broad codebase questions or independent work instead of doing every step in the main thread.",
		Safety:     domain.SafetyRead,
		ReadOnly:   true,
		SideEffect: "none",
		Permission: "task",
		Risk:       "low",
		MaxOutput:  32 << 10,
		Timeout:    10 * time.Minute,
		Parameters: tools.ParamSchema(map[string]any{
			"prompt":            tools.Prop("string", "The task. Be specific about what to find, change, and report."),
			"description":       tools.Prop("string", "A 3-5 word description for the task list and dock tab."),
			"subagent_type":     tools.Prop("string", "Explore (read-only, default) or general-purpose."),
			"run_in_background": map[string]any{"type": "boolean", "description": "Return immediately and notify the parent when the child finishes."},
		}, "prompt"),
		Run: func(ctx context.Context, raw json.RawMessage, env tools.Env) (string, error) {
			var args struct {
				Prompt          string `json:"prompt"`
				Description     string `json:"description"`
				SubagentType    string `json:"subagent_type"`
				RunInBackground bool   `json:"run_in_background"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			return e.runSubagent(ctx, strings.TrimSpace(args.Prompt), strings.TrimSpace(args.Description),
				strings.TrimSpace(args.SubagentType), args.RunInBackground, env)
		},
	}
}

func (e *Engine) runSubagent(ctx context.Context, task, description, agentType string, background bool, env tools.Env) (string, error) {
	if task == "" {
		return "", errors.New("prompt is required")
	}
	if env.Depth >= 1 {
		return "", errors.New("subagents cannot spawn subagents")
	}
	if e.subagentsMgr == nil {
		return "", errors.New("subagent runtime is not configured")
	}
	def, ok := e.subagentDefs.Get(agentType)
	if !ok {
		if agentType != "" {
			return "", fmt.Errorf("unknown subagent type %q", agentType)
		}
		def = subagent.BuiltinExplore()
	}
	if def.Background {
		background = true
	}
	mode := env.Mode
	if !mode.Valid() {
		mode = domain.ApprovalBuild
	}
	mode = subagent.PermissionMode(mode, def)
	agentID := env.CallID
	if agentID == "" {
		agentID = domain.NewID("agent")
	}
	startCtx := ctx
	if background {
		// A background child must outlive the parent turn that launched it.
		startCtx = context.WithoutCancel(ctx)
	}
	info, err := e.subagentsMgr.Start(startCtx, subagent.RunRequest{
		AgentID: agentID, ParentThreadID: env.ThreadID, AgentType: def.AgentType,
		Description: description, Prompt: task, Workspace: env.Workspace,
		ProfileID: env.ProfileID, RunID: env.RunID, Mode: mode,
		Depth: env.Depth + 1, TraceID: core.NewTraceID(), Definition: def, Background: background,
	})
	if err != nil {
		return "", err
	}
	if background {
		payload, _ := json.Marshal(map[string]any{
			"status": "async_launched", "agentId": info.ID,
			"description": info.Description, "prompt": task,
		})
		return string(payload), nil
	}
	final, err := e.subagentsMgr.Wait(ctx, info.ID)
	if err != nil {
		return "", err
	}
	if final.Status != subagent.Completed {
		if strings.TrimSpace(final.Error) != "" {
			return "", errors.New(final.Error)
		}
		return "", fmt.Errorf("subagent ended as %s", final.Status)
	}
	return limit(final.Result, 32<<10), nil
}

// onSubagentEvent injects a terminal background-child notification into the
// parent conversation, starting a turn when the parent is idle.
func (e *Engine) onSubagentEvent(info subagent.Info) {
	if info.Status == subagent.Running {
		e.mu.Lock()
		newSpawn := !e.subagentSpawned[info.ID]
		e.subagentSpawned[info.ID] = true
		e.mu.Unlock()
		if newSpawn && e.sessions != nil {
			_, _ = e.sessions.Append(info.ParentThreadID, "", core.NewTraceID(), core.EventSubagentSpawned, core.SubagentSpawnedPayload{
				AgentID: info.ID, AgentType: info.AgentType, ChildSessionID: info.ChildSessionID,
				Description: info.Description, Background: info.Background,
			})
		}
		return
	}
	if e.sessions != nil {
		_, _ = e.sessions.Append(info.ParentThreadID, "", core.NewTraceID(), core.EventSubagentStopped, core.SubagentStoppedPayload{
			AgentID: info.ID, Status: notificationStatus(info.Status), Error: info.Error,
			ToolUses: info.ToolUses, Tokens: info.Usage.Input + info.Usage.Output,
			DurationMS: info.EndedAt.Sub(info.StartedAt).Milliseconds(),
		})
	}
	if !info.Background {
		return
	}
	e.mu.Lock()
	if e.subagentNotified[info.ID] {
		e.mu.Unlock()
		return
	}
	e.subagentNotified[info.ID] = true
	busy := e.runs[info.ParentThreadID] != nil
	e.mu.Unlock()

	text := tasks.FormatNotification(tasks.Info{
		ID: info.ID, ParentThreadID: info.ParentThreadID, Kind: tasks.KindAgent,
		Status: tasks.Status(notificationStatus(info.Status)), Title: info.Description,
		Output: info.Result, Error: info.Error, StartedAt: info.StartedAt, EndedAt: info.EndedAt,
		Tokens: info.Usage.Input + info.Usage.Output, ToolUses: info.ToolUses,
	})
	msg, err := e.store.AppendMessage(domain.Message{
		ThreadID: info.ParentThreadID, Role: domain.RoleUser,
		Parts:  []domain.Part{domain.TextPart("<system-reminder>\n" + text + "\n</system-reminder>")},
		Status: domain.MessageComplete,
	})
	if err != nil {
		return
	}
	if busy {
		e.mu.Lock()
		e.queue[info.ParentThreadID] = append(e.queue[info.ParentThreadID], queuedMessage{msg: msg, intent: IntentFollowUp})
		e.mu.Unlock()
		e.notify(info.ParentThreadID)
		return
	}
	_ = e.start(info.ParentThreadID)
}

func notificationStatus(s subagent.Status) string {
	switch s {
	case subagent.Completed:
		return "completed"
	case subagent.Failed:
		return "failed"
	case subagent.Cancelled:
		return "killed"
	default:
		return "running"
	}
}
