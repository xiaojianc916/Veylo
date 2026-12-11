package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

func taskSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/agent/task", Title: "Subagent", Untrusted: true,
		Description: "Run a subagent with its own context and return its report. Use it for focused research, review or work that would flood the main conversation.",
		MaxEffects:  0,
		Schema:      taskSchema(), MaxOutput: 64 << 10,
	}
}

func taskSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"required":["agent","prompt"],
		"properties":{
			"agent":{"type":"string","description":"Subagent name from the catalog"},
			"prompt":{"type":"string","description":"Complete task description; the child cannot see this conversation"},
			"mode":{"type":"string","description":"Optional permission mode override"},
			"maxSteps":{"type":"integer","minimum":1,"maximum":100},
			"background":{"type":"boolean","description":"Return immediately and deliver the report as a reminder"},
			"output_schema":{"type":"object","description":"Optional JSON Schema the final report must satisfy"}
		}
	}`)
}

// taskTool spawns a child session. The spawner is supplied by the composition
// root through the environment, so the agent library never learns how sessions
// are stored.
type taskTool struct{}

func (taskTool) Spec() tool.Spec { return taskSpec() }

func (taskTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	agentName := strings.TrimSpace(stringArg(m, "agent"))
	prompt := strings.TrimSpace(stringArg(m, "prompt"))
	if agentName == "" || prompt == "" {
		return tool.Plan{}, fmt.Errorf("agent and prompt are required")
	}
	return tool.Plan{
		Targets: []tool.Target{{Kind: tool.TargetResource, Value: "agent:" + agentName}},
	}, nil
}

func (taskTool) Run(ctx context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	agentName := strings.TrimSpace(stringArg(m, "agent"))
	prompt := strings.TrimSpace(stringArg(m, "prompt"))
	if env.Spawner == nil {
		return tool.ErrorResult("Subagents are not available in this session."), nil
	}
	background := boolArg(m, "background", false)
	var outputSchema json.RawMessage
	if v, ok := m["output_schema"]; ok && v != nil {
		if raw, err := json.Marshal(v); err == nil {
			outputSchema = raw
		}
	}
	child, err := env.Spawner.Spawn(ctx, tool.ChildSpec{
		Agent:        agentName,
		Parent:       env.Session,
		Call:         call.ID,
		Prompt:       prompt,
		Workspace:    env.WorkspaceRoot,
		Mode:         stringArg(m, "mode"),
		MaxSteps:     intArg(m, "maxSteps", 0),
		Background:   background,
		OutputSchema: outputSchema,
	})
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot start subagent %q: %v", agentName, err)), nil
	}
	if background {
		return tool.TextResult(fmt.Sprintf(
			"Subagent %q is running in the background. Its report will arrive as a reminder in this conversation.", agentName)), nil
	}
	res, err := child.Wait(ctx)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Subagent %q failed: %v", agentName, err)), nil
	}
	report := partsText(res.Content)
	if res.IsError {
		return tool.ErrorResult(fmt.Sprintf("Subagent %q could not finish the task:\n%s", agentName, report)), nil
	}
	return tool.TextResult(fmt.Sprintf("Subagent %q report:\n%s", agentName, report)), nil
}

func partsText(parts []core.Part) string {
	var b strings.Builder
	for _, p := range parts {
		if p.Kind == core.PartText {
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(p.Text)
		}
	}
	return strings.TrimSpace(b.String())
}
