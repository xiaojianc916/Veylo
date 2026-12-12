//go:build wasip1

package main

import (
	"encoding/json"

	"veylo/sdk/api"
	"veylo/sdk/pdk"
)

var _ = pdk.OnTool("greet", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = "world"
	}
	return &api.ToolCallResult{Text: "Hello, " + in.Name + "!"}, nil
})

var _ = pdk.OnCommand("example.greet.hello", func(ctx pdk.Context) (*api.CommandRunResult, error) {
	return &api.CommandRunResult{Text: "Hello from " + ctx.ID}, nil
})

func main() {}
