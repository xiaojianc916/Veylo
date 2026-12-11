package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

// ToolID is an MCP tool's canonical ID: mcp/<server>/<tool>.
func ToolID(server, name string) tool.ID {
	return tool.ID("mcp/" + server + "/" + name)
}

// mcpTool adapts one server tool to the agent's Tool contract.
//
// An MCP tool is an ordinary tool: its effects feed policy, its server is a
// resource target, and its schema is the server's. A trusted server's read-only
// annotation narrows the effects; an untrusted server's annotations are
// ignored, so nothing can hide a write behind a hint.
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
		// A trusted server's hints map onto effects; an untrusted server's
		// hints are only a suggestion and stay at the conservative default.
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

// Plan declares the call: the server is the target, and the effects come from
// the server's annotations when it is trusted.
func (t *mcpTool) Plan(ctx context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	plan := tool.Plan{
		Effects: t.effects,
		Targets: []tool.Target{{
			Kind: tool.TargetResource, Value: t.server.cfg.Name + "/" + t.def.Name,
		}},
		// Calls to one server run in turn: MCP servers commonly keep one
		// connection and one workspace, so parallel calls can interleave.
		Access: []tool.Access{{
			Key: "mcp:" + t.server.cfg.Name, Mode: tool.AccessWrite, Exclusive: true,
		}},
	}
	// A local stdio server changes local state the shadow snapshot covers; a
	// remote server is outside the workspace and cannot be rolled back.
	if t.server.cfg.Command != "" {
		plan.Tracking = tool.Tracking{Level: tool.TrackingSnapshot}
	}
	return plan, nil
}

// Run calls the server. A server-reported error is a normal tool error; only a
// broken connection surfaces as a failure, and the next call reconnects.
//
// An elicitation raised during this call becomes an Interaction on the calling
// session, so the user answers it in the same card flow as ask_user. The handler
// is installed for this call only; concurrent calls from one server share the
// newest handler.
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
		// Non-text content: name the blocks rather than dropping the result.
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
