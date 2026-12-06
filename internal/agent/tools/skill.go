package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"poietica/internal/agent/tool"
)

func skillSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/prompt/skill", Title: "Load skill",
		Description: "Load a skill's instructions by name. The catalog of available skills is in the system prompt.",
		MaxEffects:  tool.EffectRead,
		Schema:      skillSchema(), MaxOutput: 128 << 10,
	}
}

func skillSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"required":["name"],
		"properties":{
			"name":{"type":"string","description":"Skill name exactly as listed in the catalog"}
		}
	}`)
}

// skillTool expands one catalog entry into its full instructions. Loading is
// progressive disclosure: the prompt only carries names and descriptions, and
// the body is fetched when the model decides it needs it.
type skillTool struct{}

func (skillTool) Spec() tool.Spec { return skillSpec() }

func (skillTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	name := strings.TrimSpace(stringArg(m, "name"))
	if name == "" {
		return tool.Plan{}, fmt.Errorf("name is required")
	}
	return tool.Plan{
		Effects: tool.EffectRead,
		Targets: []tool.Target{{Kind: tool.TargetResource, Value: "skill:" + name}},
		Access:  []tool.Access{{Key: "skill:" + name, Mode: tool.AccessRead}},
	}, nil
}

func (skillTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	name := strings.TrimSpace(stringArg(m, "name"))
	if env.Skills == nil {
		return tool.ErrorResult("Skills are not available in this session."), nil
	}
	content, ok := env.Skills.LoadSkill(env.WorkspaceRoot, name)
	if !ok {
		return tool.ErrorResult(fmt.Sprintf("No enabled skill named %q. Use a name from the catalog in the system prompt.", name)), nil
	}
	if strings.TrimSpace(content) == "" {
		return tool.ErrorResult(fmt.Sprintf("Skill %q has no instructions.", name)), nil
	}
	return tool.TextResult(fmt.Sprintf("<skill name=%q>\n%s\n</skill>", name, strings.TrimSpace(content))), nil
}
