//go:build wasip1

// Package main is the host test plugin: three tools, a command, a panel and a
// hook, plus host-function use under two different permissions.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"veylo/sdk/api"
	"veylo/sdk/pdk"
	"veylo/sdk/uischema"
)

var _ = pdk.OnTool("echo", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
	var in struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, err
	}
	if err := pdk.KVSet("last", in.Text); err != nil {
		return nil, err
	}
	value, found, err := pdk.KVGet("last")
	if err != nil {
		return nil, err
	}
	if !found {
		value = "missing"
	}
	return &api.ToolCallResult{Text: "echo:" + value, Display: json.RawMessage(`{"kind":"text"}`)}, nil
})

var _ = pdk.OnTool("read_own", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
	data, _, err := pdk.ReadFile(filepath.Join(ctx.Dir, "plugin.json"))
	if err != nil {
		return nil, err
	}
	return &api.ToolCallResult{Text: "manifest bytes: " + itoa(len(data))}, nil
})

var _ = pdk.OnTool("spin", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
	for i := 0; ; i++ {
		_ = i
	}
})

var _ = pdk.OnCommand("fixture.demo.run", func(ctx pdk.Context) (*api.CommandRunResult, error) {
	return &api.CommandRunResult{Text: "ran " + ctx.ID}, nil
})

var _ = pdk.OnPanel("fixture.demo.panel", func(ctx pdk.Context, req api.PanelRenderRequest) (*api.PanelResult, error) {
	return &api.PanelResult{Title: "Fixture", Root: uischema.Node{
		Type: uischema.Stack,
		Children: []uischema.Node{
			{Type: uischema.Text, Text: "mode " + settings(ctx)},
			{Type: uischema.Button, ID: "refresh", Text: "Refresh", Action: &uischema.Action{Kind: "click"}},
		},
	}}, nil
})

var _ = pdk.OnPanelAction("fixture.demo.panel", func(ctx pdk.Context, req api.PanelActionRequest) ([]byte, error) {
	return json.Marshal(api.PanelResult{Root: uischema.Node{Type: uischema.Text, Text: "clicked " + req.Node}})
})

var _ = pdk.OnHook("PreToolUse", func(ctx pdk.Context, req api.HookRequest) (*api.HookResult, error) {
	return &api.HookResult{Decision: "ask", Reason: "fixture says ask", Context: "saw " + req.Tool}, nil
})

func settings(ctx pdk.Context) string {
	if v, ok := ctx.Settings["fixture.demo.mode"].(string); ok {
		return v
	}
	return "unset"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var out []byte
	for n > 0 {
		out = append([]byte{byte('0' + n%10)}, out...)
		n /= 10
	}
	return string(out)
}

func main() {
	// A reactor module never runs main; this is here so the fixture looks like
	// an ordinary Go program to the compiler.
	_ = os.Args
}
