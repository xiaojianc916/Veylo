package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"poietica/internal/tools"
)

type fakeClient struct {
	tools []ToolInfo
	calls []string
}

func (f *fakeClient) Initialize(context.Context) error { return nil }
func (f *fakeClient) ListTools(context.Context) ([]ToolInfo, error) {
	return f.tools, nil
}
func (f *fakeClient) CallTool(_ context.Context, name string, _ json.RawMessage) (string, error) {
	f.calls = append(f.calls, name)
	return "result:" + name, nil
}
func (f *fakeClient) Close() error { return nil }

func TestManagerRegistersAndCallsTools(t *testing.T) {
	reg := tools.NewRegistry()
	m := NewManager(reg)
	fake := &fakeClient{tools: []ToolInfo{{Name: "echo", Description: "Echo", InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)}}}
	m.SetFactory(func(ServerConfig) (ClientPort, error) { return fake, nil })
	m.Add(ServerConfig{Name: "demo", Command: "x"})
	if err := m.Connect(context.Background(), "demo"); err != nil {
		t.Fatal(err)
	}
	status := m.Status()
	if len(status) != 1 || !status[0].Connected || status[0].Tools != 1 {
		t.Fatalf("status = %+v", status)
	}
	tool, ok := reg.Get("mcp__demo__echo")
	if !ok || tool.Source != "mcp:demo" {
		t.Fatalf("tool = %+v ok=%v", tool, ok)
	}
	out, err := tool.Run(context.Background(), json.RawMessage(`{"text":"hi"}`), tools.Env{})
	if err != nil || !strings.Contains(out, "result:echo") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	m.Disconnect("demo")
	if _, ok := reg.Get("mcp__demo__echo"); ok {
		t.Fatal("tool should be removed on disconnect")
	}
	if status := m.Status(); status[0].Connected {
		t.Fatalf("status = %+v", status)
	}
}

func TestSplitName(t *testing.T) {
	s, tool, ok := splitName("mcp__srv__do_thing")
	if !ok || s != "srv" || tool != "do_thing" {
		t.Fatalf("split = %q %q %v", s, tool, ok)
	}
	if _, _, ok := splitName("read_file"); ok {
		t.Fatal("plain tool name should not parse")
	}
}
