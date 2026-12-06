package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"poietica/internal/agent/core"
	"poietica/internal/agent/tool"
)

func todoSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/task/todo", Title: "Todo list",
		Description: "Replace the task list for a multi-step job. Send the complete list every time; mark exactly one item in_progress while working on it.",
		MaxEffects:  0,
		Schema:      todoSchema(), MaxOutput: 16 << 10,
	}
}

func todoSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"required":["todos"],
		"properties":{
			"todos":{"type":"array","items":{
				"type":"object",
				"required":["content","status"],
				"properties":{
					"content":{"type":"string"},
					"status":{"type":"string","enum":["pending","in_progress","completed"]}
				}
			}}
		}
	}`)
}

// todoTool stores the plan progress. The session projection reads the newest
// todo call, so the list needs no event of its own.
type todoTool struct{}

func (todoTool) Spec() tool.Spec { return todoSpec() }

func (todoTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	if _, err := parseTodos(args); err != nil {
		return tool.Plan{}, err
	}
	return tool.Plan{}, nil
}

func (todoTool) Run(_ context.Context, _ tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	todos, err := parseTodos(call.Args)
	if err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	var b strings.Builder
	done := 0
	for _, item := range todos {
		switch item.Status {
		case core.TodoCompleted:
			done++
			b.WriteString("[x] ")
		case core.TodoInProgress:
			b.WriteString("[~] ")
		default:
			b.WriteString("[ ] ")
		}
		b.WriteString(item.Content)
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\n%d of %d items complete.", done, len(todos))
	return tool.TextResult(b.String()), nil
}

// parseTodos validates the list shape.
func parseTodos(raw json.RawMessage) ([]core.TodoItem, error) {
	var args struct {
		Todos []core.TodoItem `json:"todos"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("todos: %w", err)
	}
	for i, item := range args.Todos {
		if strings.TrimSpace(item.Content) == "" {
			return nil, fmt.Errorf("todo %d has no content", i+1)
		}
		switch item.Status {
		case core.TodoPending, core.TodoInProgress, core.TodoCompleted:
		default:
			return nil, fmt.Errorf("todo %d has unknown status %q", i+1, item.Status)
		}
	}
	return args.Todos, nil
}
