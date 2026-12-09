package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

func taskOutputSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/agent/task_output", Title: "Task output",
		Description: "Read a background task's output. Use `block: true` to wait briefly for it to finish; the task keeps running if the wait times out.",
		MaxEffects:  tool.EffectRead,
		Schema: json.RawMessage(`{
			"type":"object","required":["task_id"],
			"properties":{
				"task_id":{"type":"string","description":"The task ID returned when the task started"},
				"block":{"type":"boolean","description":"Wait for the task to finish (or the timeout) before reading"},
				"timeout":{"type":"integer","minimum":1,"maximum":600000,"description":"Wait limit in milliseconds when block is true. Defaults to 30000."},
				"max_bytes":{"type":"integer","minimum":1,"description":"Maximum output bytes to return. Defaults to 65536."}
			}
		}`),
		MaxOutput: 64 << 10,
		Timeout:   11 * time.Minute,
	}
}

type taskOutputTool struct{}

func (taskOutputTool) Spec() tool.Spec { return taskOutputSpec() }

func (taskOutputTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	if strings.TrimSpace(aliasString(m, "task_id")) == "" {
		return tool.Plan{}, fmt.Errorf("task_id is required")
	}
	return tool.Plan{
		Effects: tool.EffectRead,
		Targets: []tool.Target{{Kind: tool.TargetResource, Value: "task:" + aliasString(m, "task_id")}},
	}, nil
}

func (taskOutputTool) Run(ctx context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	taskID := strings.TrimSpace(aliasString(m, "task_id"))
	if env.Tasks == nil {
		return tool.ErrorResult("Background tasks are not available in this session."), nil
	}
	if boolArg(m, "block", false) {
		waitMS := intArg(m, "timeout", 30_000)
		if waitMS <= 0 || waitMS > 600_000 {
			waitMS = 30_000
		}
		deadline := time.Now().Add(time.Duration(waitMS) * time.Millisecond)
		for {
			task, ok := env.Tasks.Get(taskID)
			if !ok || task.Done() || time.Now().After(deadline) {
				break
			}
			select {
			case <-ctx.Done():
				return tool.ErrorResult("Cancelled while waiting for the task."), nil
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	text, task, err := env.Tasks.Output(taskID, int64(intArg(m, "max_bytes", 64<<10)))
	if err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	if text == "" {
		text = "(no output yet)"
	}
	header := fmt.Sprintf("Task %s (%s): %s", task.ID, task.Kind, task.Status)
	if task.ExitCode != 0 {
		header += fmt.Sprintf(", exit %d", task.ExitCode)
	}
	if task.Error != "" {
		header += ", error: " + task.Error
	}
	body := header + "\n\n" + text
	display, _ := json.Marshal(map[string]any{
		"kind": "task", "taskId": task.ID, "status": task.Status,
		"exitCode": task.ExitCode, "output": text,
	})
	return tool.Result{Content: []core.Part{{Kind: core.PartText, Text: body}}, Display: display}, nil
}

func taskStopSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/agent/task_stop", Title: "Stop task",
		Description: "Stop a running background task and its process tree.",
		MaxEffects:  tool.EffectExec,
		Schema: json.RawMessage(`{
			"type":"object","required":["task_id"],
			"properties":{"task_id":{"type":"string","description":"The task ID to stop"}}
		}`),
		MaxOutput: 4 << 10,
		Timeout:   30 * time.Second,
	}
}

type taskStopTool struct{}

func (taskStopTool) Spec() tool.Spec { return taskStopSpec() }

func (taskStopTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	if strings.TrimSpace(aliasString(m, "task_id")) == "" {
		return tool.Plan{}, fmt.Errorf("task_id is required")
	}
	return tool.Plan{
		Effects: tool.EffectExec,
		Targets: []tool.Target{{Kind: tool.TargetResource, Value: "task:" + aliasString(m, "task_id")}},
		Access:  []tool.Access{{Key: "task:" + aliasString(m, "task_id"), Exclusive: true}},
	}, nil
}

func (taskStopTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	taskID := strings.TrimSpace(aliasString(m, "task_id"))
	if env.Tasks == nil {
		return tool.ErrorResult("Background tasks are not available in this session."), nil
	}
	if task, ok := env.Tasks.Get(taskID); !ok {
		return tool.ErrorResult(fmt.Sprintf("Unknown task %q.", taskID)), nil
	} else if task.Done() {
		return tool.TextResult(fmt.Sprintf("Task %s is already %s.", task.ID, task.Status)), nil
	}
	if !env.Tasks.Stop(taskID) {
		return tool.ErrorResult(fmt.Sprintf("Task %q could not be stopped.", taskID)), nil
	}
	return tool.TextResult(fmt.Sprintf("Stopping task %s. Its process tree was signalled; use TaskOutput to confirm the final status.", taskID)), nil
}
