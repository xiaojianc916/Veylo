package agent

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"poietica/internal/agent/subagent"
	"poietica/internal/agent/tasks"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

// taskStopTool lets the main agent stop a background child or shell task.
// Subagents cannot use it: the global deny set removes it from their pool.
func (e *Engine) taskStopTool() tools.Tool {
	return tools.Tool{
		Name: "task_stop",
		Description: "Stop a running background task or subagent by id. " +
			"Use it only when there is concrete evidence the task is stuck or no longer needed.",
		Safety: domain.SafetyRead, ReadOnly: true, SideEffect: "session",
		Permission: "task", Risk: "low",
		Parameters: tools.ParamSchema(map[string]any{
			"task_id": tools.Prop("string", "The task or agent id."),
			"reason":  tools.Prop("string", "Why it is being stopped."),
		}, "task_id"),
		Run: func(_ context.Context, raw json.RawMessage, _ tools.Env) (string, error) {
			var in struct {
				TaskID string `json:"task_id"`
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return "", err
			}
			if in.TaskID == "" {
				return "", errors.New("task_id is required")
			}
			if e.subagentsMgr != nil && e.subagentsMgr.Stop(in.TaskID, "model") {
				return "Stopped subagent " + in.TaskID, nil
			}
			if e.tasks != nil && e.tasks.Stop(in.TaskID, "model") {
				return "Stopped task " + in.TaskID, nil
			}
			return "", errors.New("no running task with id " + in.TaskID)
		},
	}
}

// taskOutputTool reads a background task's status and output. With block=true
// it waits for a subagent to finish, bounded by the tool timeout.
func (e *Engine) taskOutputTool() tools.Tool {
	return tools.Tool{
		Name: "task_output",
		Description: "Read a background task or subagent's status and output. " +
			"Set block=true to wait for a subagent to finish.",
		Safety: domain.SafetyRead, ReadOnly: true, SideEffect: "none",
		Permission: "task", Risk: "low", Timeout: 60 * time.Second,
		Parameters: tools.ParamSchema(map[string]any{
			"task_id": tools.Prop("string", "The task or agent id."),
			"block":   map[string]any{"type": "boolean", "description": "Wait for a subagent to finish."},
		}, "task_id"),
		Run: func(ctx context.Context, raw json.RawMessage, _ tools.Env) (string, error) {
			var in struct {
				TaskID string `json:"task_id"`
				Block  bool   `json:"block"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return "", err
			}
			if in.TaskID == "" {
				return "", errors.New("task_id is required")
			}
			if e.subagentsMgr != nil {
				if info := e.subagentsMgr.GetInfo(in.TaskID); info.ID != "" {
					if in.Block && info.Status == subagent.Running {
						waitCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
						info, _ = e.subagentsMgr.Wait(waitCtx, in.TaskID)
						cancel()
					}
					payload, _ := json.Marshal(map[string]any{
						"task_id": info.ID, "status": info.Status, "agent_type": info.AgentType,
						"description": info.Description, "error": info.Error,
						"tool_uses": info.ToolUses, "tokens": info.Usage.Input + info.Usage.Output,
					})
					if info.Result != "" {
						payload = append(payload, []byte("\n"+info.Result)...)
					}
					return string(payload), nil
				}
			}
			if e.tasks != nil {
				if info, ok := e.tasks.Get(in.TaskID); ok {
					return FormatTaskInfo(info), nil
				}
			}
			return "", errors.New("no task with id " + in.TaskID)
		},
	}
}

// FormatTaskInfo renders one task for the model.
func FormatTaskInfo(t tasks.Info) string {
	payload, _ := json.Marshal(map[string]any{
		"task_id": t.ID, "kind": t.Kind, "status": t.Status,
		"title": t.Title, "error": t.Error, "output": t.Output,
	})
	return string(payload)
}
