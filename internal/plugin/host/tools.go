package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
	"veylo/internal/plugin/manifest"
	"veylo/internal/plugin/wasm"
	sdk "veylo/sdk/api"
)

// pluginTool adapts one manifest-declared tool to the agent's Tool contract.
//
// The spec comes from the manifest, so the model sees the tool without the
// plugin being loaded. Plan asks the plugin (or falls back to the manifest's
// effects) and the host rejects a plan that exceeds the manifest's ceiling; Run
// activates the plugin on first use.
type pluginTool struct {
	host     *Host
	manifest *manifest.Plugin
	decl     manifest.Tool
	spec     tool.Spec
}

// newTool validates a tool declaration and builds its adapter.
func (h *Host) newTool(man *manifest.Plugin, decl manifest.Tool) (*pluginTool, error) {
	schema, err := man.ToolSchema(decl.Name)
	if err != nil {
		return nil, err
	}
	effects, err := effectsFromNames(decl.Effects)
	if err != nil {
		return nil, fmt.Errorf("plugin %s tool %s: %w", man.ID, decl.Name, err)
	}
	return &pluginTool{
		host: h, manifest: man, decl: decl,
		spec: tool.Spec{
			ID:          ToolID(man.ID, decl.Name),
			Title:       decl.Name,
			Description: decl.Description,
			Schema:      schema,
			MaxEffects:  effects,
			Timeout:     h.opts.Timeout,
			Deferred:    decl.Deferred,
		},
	}, nil
}

// Spec implements tool.Tool.
func (t *pluginTool) Spec() tool.Spec { return t.spec }

// Plan declares the call's side effects. The plugin's answer is validated
// against the manifest's static ceiling: a plugin cannot claim fewer effects
// than it declared and then do more, because the ceiling is what policy sees.
func (t *pluginTool) Plan(ctx context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	plan := tool.Plan{Effects: t.spec.MaxEffects}
	var res sdk.ToolPlanResult
	err := t.host.invoke(ctx, t.manifest.ID, PriorityTool, sdk.FnToolPlan, sdk.ToolPlanRequest{
		Name: t.decl.Name, Args: args, Session: string(env.Session),
		Workspace: env.WorkspaceRoot,
	}, &res)
	if err != nil {
		// A plan hook that fails must not widen anything: fall back to the
		// manifest, which is the same effect set the model was told about.
		t.host.opts.Logger.Debug("plugin tool plan failed", "plugin", t.manifest.ID, "tool", t.decl.Name, "err", err)
		return plan, nil
	}
	if len(res.Effects) == 0 {
		return plan, nil
	}
	effects, err := effectsFromNames(res.Effects)
	if err != nil {
		return tool.Plan{}, err
	}
	if effects.Exceeds(t.spec.MaxEffects) {
		return tool.Plan{}, fmt.Errorf("plugin %s tool %s proposed effects %s beyond the declared %s",
			t.manifest.ID, t.decl.Name, effects, t.spec.MaxEffects)
	}
	plan.Effects = effects
	plan.Targets = convertTargets(res.Targets)
	plan.Access = convertAccess(res.Access)
	plan.Dialect = res.Dialect
	plan.Preview = res.Preview
	switch res.Tracking.Level {
	case "exact":
		plan.Tracking = tool.Tracking{Level: tool.TrackingExact, Paths: res.Tracking.Paths}
	case "snapshot":
		plan.Tracking = tool.Tracking{Level: tool.TrackingSnapshot}
	}
	return plan, nil
}

// Run calls the plugin. A plugin-reported error becomes a model-visible error
// result, not a failed call; only a crash surfaces as an error.
func (t *pluginTool) Run(ctx context.Context, env tool.Env, call tool.Call, plan tool.Plan) (tool.Result, error) {
	var res sdk.ToolCallResult
	err := t.host.invoke(ctx, t.manifest.ID, PriorityTool, sdk.FnToolCall, sdk.ToolCallRequest{
		Name: t.decl.Name, Args: call.Args, CallID: string(call.ID),
		Session: string(env.Session), Workspace: env.WorkspaceRoot,
	}, &res)
	if err != nil {
		var pluginErr *wasm.PluginError
		if errors.As(err, &pluginErr) {
			return tool.ErrorResult(pluginErr.Message), nil
		}
		return tool.Result{}, err
	}
	out := tool.Result{Content: []core.Part{{Kind: core.PartText, Text: res.Text}}, Display: res.Display, IsError: res.IsError}
	if len(res.Artifacts) > 0 {
		out.Artifacts = t.host.convertArtifacts(res.Artifacts)
	}
	return out, nil
}
