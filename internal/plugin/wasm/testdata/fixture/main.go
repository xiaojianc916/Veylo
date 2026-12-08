//go:build wasip1

// Package main is the wasm test fixture: one of every ABI function the host
// calls, including a tool that never returns so the deadline can be tested.
package main

import (
	"encoding/json"

	"veylo/sdk/api"
	"veylo/sdk/pdk"
	"veylo/sdk/uischema"
)

var _ = pdk.OnActivate(func(ctx pdk.Context) error {
	pdk.Log("info", "activated "+ctx.ID)
	return nil
})

var _ = pdk.OnTool("echo", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
	var in struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, err
	}
	return &api.ToolCallResult{Text: in.Text}, nil
})

// kv exercises the host-call result buffer in both directions.
var _ = pdk.OnTool("kv", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
	if err := pdk.KVSet("last", "value"); err != nil {
		return nil, err
	}
	value, found, err := pdk.KVGet("last")
	if err != nil {
		return nil, err
	}
	if !found {
		value = "missing"
	}
	keys, err := pdk.KVList("")
	if err != nil {
		return nil, err
	}
	out, _ := json.Marshal(map[string]any{"value": value, "keys": keys})
	return &api.ToolCallResult{Text: string(out)}, nil
})

// panic traps the module, to prove a plugin crash is contained.
var _ = pdk.OnTool("panic", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
	panic("fixture panic")
})

// spin never returns; the host's deadline must abort it.
var _ = pdk.OnTool("spin", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
	for i := 0; ; i++ {
		_ = i
	}
})

var _ = pdk.OnToolPlan("echo", func(ctx pdk.Context, args json.RawMessage) (*api.ToolPlanResult, error) {
	return &api.ToolPlanResult{
		Effects: []string{api.EffectNetwork},
		Targets: []api.Target{{Kind: "host", Value: "api.example.com"}},
		Access:  []api.Access{{Key: "net:api.example.com", Mode: "read"}},
	}, nil
})

var _ = pdk.OnCommand("fixture.run", func(ctx pdk.Context) (*api.CommandRunResult, error) {
	return &api.CommandRunResult{Text: "ran"}, nil
})

var _ = pdk.OnPanel("fixture.panel", func(ctx pdk.Context, req api.PanelRenderRequest) (*api.PanelResult, error) {
	return &api.PanelResult{Title: "Fixture", Root: uischema.Node{
		Type: uischema.Stack,
		Children: []uischema.Node{
			{Type: uischema.Text, Text: "hello " + req.Form["name"]},
			{Type: uischema.Input, ID: "name", Label: "Name", Value: "web"},
			{Type: uischema.Button, ID: "go", Text: "Go", Action: &uischema.Action{Kind: "click", Payload: json.RawMessage(`{"n":1}`)}},
		},
	}}, nil
})

var _ = pdk.OnPanelAction("fixture.panel", func(ctx pdk.Context, req api.PanelActionRequest) ([]byte, error) {
	return json.Marshal(api.PanelResult{Root: uischema.Node{
		Type: uischema.Text,
		Text: "clicked " + req.Node + "=" + req.Form["name"],
	}})
})

var _ = pdk.OnHook("PreToolUse", func(ctx pdk.Context, req api.HookRequest) (*api.HookResult, error) {
	return &api.HookResult{Decision: "ask", Reason: "fixture", Context: "hook saw " + req.Tool}, nil
})

var _ = pdk.OnEvent("tool.finished", func(ctx pdk.Context, req api.EventRequest) error {
	pdk.Log("debug", "event "+req.Name)
	return nil
})

func main() {}
