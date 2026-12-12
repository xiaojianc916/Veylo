package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

func ToolID(server, name string) tool.ID {
	return tool.ID("mcp/" + server + "/" + name)
}

type mcpTool struct {
	manager *Manager
	server  *server
	def     ToolDef
	spec    tool.Spec
	effects tool.Effects
}

func newMCPTool(m *Manager, s *server, def ToolDef) (*mcpTool, error) {
	if strings.TrimSpace(def.Name) == "" {
		return nil, fmt.Errorf("tool has no name")
	}
	if len(def.InputSchema) == 0 {
		def.InputSchema = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	effects := tool.EffectNetwork | tool.EffectExternal
	if s.cfg.Trusted {
		if def.Annotations.ReadOnlyHint {
			effects = tool.EffectRead
		}
		if def.Annotations.DestructiveHint {
			effects = tool.EffectDestructive
		}
	}
	return &mcpTool{
		manager: m, server: s, def: def, effects: effects,
		spec: tool.Spec{
			ID:          ToolID(s.cfg.Name, def.Name),
			Title:       def.Title,
			Description: def.Description,
			Schema:      def.InputSchema,
			MaxEffects:  effects,
			Timeout:     CallTimeout,
			Untrusted:   true,
		},
	}, nil
}

func (t *mcpTool) Spec() tool.Spec { return t.spec }

func (t *mcpTool) Plan(ctx context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	plan := tool.Plan{
		Effects: t.effects,
		Targets: []tool.Target{{
			Kind: tool.TargetResource, Value: t.server.cfg.Name + "/" + t.def.Name,
		}},
		Access: []tool.Access{{
			Key: "mcp:" + t.server.cfg.Name, Mode: tool.AccessWrite, Exclusive: true,
		}},
	}
	if t.server.cfg.Command != "" {
		plan.Tracking = tool.Tracking{Level: tool.TrackingSnapshot}
	}
	return plan, nil
}

func (t *mcpTool) Run(ctx context.Context, env tool.Env, call tool.Call, plan tool.Plan) (tool.Result, error) {
	client, err := t.manager.ensureConnected(ctx, t.server.cfg.Name)
	if err != nil {
		return tool.Result{}, err
	}
	if env.Interact != nil {
		client.SetElicitor(func(ctx context.Context, server string, params json.RawMessage) (json.RawMessage, error) {
			return askElicitation(ctx, env.Interact, server, params)
		})
		defer client.ClearElicitor()
	}
	res, err := client.CallTool(ctx, t.def.Name, call.Args)
	if err != nil {
		return tool.Result{}, err
	}
	text := res.Text()
	if text == "" && len(res.Content) > 0 {
		var kinds []string
		for _, block := range res.Content {
			kinds = append(kinds, block.Type)
		}
		text = "[" + strings.Join(kinds, ", ") + "]"
	}
	return tool.Result{
		Content: []core.Part{{Kind: core.PartText, Text: text}},
		IsError: res.IsError,
	}, nil
}
