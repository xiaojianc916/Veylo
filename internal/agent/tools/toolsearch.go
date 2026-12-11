package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

// toolSearch finds tools the prompt listed by name only. A tool set that gets
// too large for the prompt marks the non-core tools Deferred; this is how the
// model loads one back without carrying every schema in every request.
type toolSearchTool struct{}

func (toolSearchTool) Spec() tool.Spec {
	return tool.Spec{
		ID:          "builtin/agent/tool_search",
		Title:       "Search tools",
		Description: "Find a deferred tool by name or purpose and return its parameters.",
		Schema: json.RawMessage(`{
			"type":"object",
			"properties":{"query":{"type":"string","description":"Words to match against tool names and descriptions"}},
			"required":["query"]
		}`),
		MaxEffects: tool.EffectRead,
	}
}

func (toolSearchTool) Plan(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
	return tool.Plan{Effects: tool.EffectRead}, nil
}

func (toolSearchTool) Run(ctx context.Context, env tool.Env, call tool.Call, plan tool.Plan) (tool.Result, error) {
	if env.Tools == nil {
		return tool.ErrorResult("Tool search is not available."), nil
	}
	var args struct {
		Query string `json:"query"`
	}
	_ = json.Unmarshal(call.Args, &args)
	found := env.Tools.Search(args.Query, 12)
	if len(found) == 0 {
		return tool.Result{Content: []core.Part{{Kind: core.PartText, Text: "No deferred tool matches " + strings.TrimSpace(args.Query) + "."}}}, nil
	}
	var b strings.Builder
	b.WriteString("Deferred tools you can call directly:\n")
	activated := make([]tool.ID, 0, len(found))
	for _, t := range found {
		fmt.Fprintf(&b, "\n%s (%s): %s\nparameters: %s\n", t.Model, t.Canonical, t.Description, string(t.Schema))
		activated = append(activated, t.Canonical)
	}
	return tool.Result{
		Content:   []core.Part{{Kind: core.PartText, Text: b.String()}},
		Activated: activated,
	}, nil
}
