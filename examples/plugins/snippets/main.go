//go:build wasip1

// Package main saves snippets in the plugin's key-value store and lists them in
// a dock panel, using declarative UI only.
package main

import (
	"encoding/json"
	"sort"
	"strconv"

	"veylo/sdk/api"
	"veylo/sdk/pdk"
	"veylo/sdk/uischema"
)

const prefix = "snippet/"

var _ = pdk.OnTool("save_snippet", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
	var in struct {
		Name string `json:"name"`
		Body string `json:"body"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, err
	}
	if in.Name == "" || in.Body == "" {
		return nil, errText("name and body are required")
	}
	if err := pdk.KVSet(prefix+in.Name, in.Body); err != nil {
		return nil, err
	}
	return &api.ToolCallResult{Text: "saved " + in.Name}, nil
})

var _ = pdk.OnPanel("example.snippets.panel", func(ctx pdk.Context, req api.PanelRenderRequest) (*api.PanelResult, error) {
	keys, err := pdk.KVList(prefix)
	if err != nil {
		return nil, err
	}
	sort.Strings(keys)
	limit := limitOf(ctx)
	children := []uischema.Node{
		{Type: uischema.Text, Text: "Saved snippets (" + strconv.Itoa(len(keys)) + ")"},
	}
	if len(keys) == 0 {
		children = append(children, uischema.Node{
			Type: uischema.Text, Text: "Ask the agent to save one, then reload.",
			Level: "info",
		})
	}
	for i, key := range keys {
		if i >= limit {
			break
		}
		body, _, err := pdk.KVGet(key)
		if err != nil {
			return nil, err
		}
		children = append(children, uischema.Node{
			Type: uischema.Card,
			Children: []uischema.Node{
				{Type: uischema.Badge, Text: trim(key, prefix), Level: "accent"},
				{Type: uischema.Markdown, Text: body},
			},
		})
	}
	children = append(children, uischema.Node{
		Type: uischema.Button, ID: "reload", Text: "Reload",
		Action: &uischema.Action{Kind: "click"},
	})
	return &api.PanelResult{Title: "Snippets", Root: uischema.Node{Type: uischema.Stack, Children: children}}, nil
})

var _ = pdk.OnPanelAction("example.snippets.panel", func(ctx pdk.Context, req api.PanelActionRequest) ([]byte, error) {
	if err := pdk.InvalidatePanel("example.snippets.panel"); err != nil {
		return nil, err
	}
	return json.Marshal(api.PanelResult{Title: "Snippets", Root: uischema.Node{
		Type: uischema.Text, Text: "reloading…",
	}})
})

// limitOf reads the plugin's declared setting.
func limitOf(ctx pdk.Context) int {
	switch v := ctx.Settings["example.snippets.limit"].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return 20
}

func trim(s, prefix string) string {
	if len(s) > len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):]
	}
	return s
}

// errText is a tiny error type, so the plugin does not import errors just for
// one message.
type errText string

func (e errText) Error() string { return string(e) }

func main() {}
