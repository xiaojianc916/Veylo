package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

func todoReadSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/task/todo_read", Title: "Read todo list",
		Description: "Read the session's current todo list. Use it after context compaction or when you need to confirm what is left.",
		MaxEffects:  0,
		Schema: json.RawMessage(`{
			"type":"object",
			"properties":{},
			"additionalProperties":false
		}`),
		MaxOutput: 16 << 10,
	}
}

type todoReadTool struct{}

func (todoReadTool) Spec() tool.Spec { return todoReadSpec() }

func (todoReadTool) Plan(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
	return tool.Plan{}, nil
}

func (todoReadTool) Run(_ context.Context, env tool.Env, _ tool.Call, _ tool.Plan) (tool.Result, error) {
	if env.Todos == nil {
		return tool.ErrorResult("The todo list is not available in this session."), nil
	}
	todos := env.Todos()
	if len(todos) == 0 {
		return tool.TextResult("The todo list is empty."), nil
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
