package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

const nl = '\n'

// TestMain doubles as the fake server: when the helper environment variable is
// set, the test binary speaks MCP on stdio instead of running tests.
func TestMain(m *testing.M) {
	if os.Getenv("VEYLO_MCP_HELPER") == "1" {
		runHelper()
		return
	}
	os.Exit(m.Run())
}

func helperConfig(t *testing.T) Config {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Config{
		Name: "fake", Command: exe,
		Env:    map[string]string{"VEYLO_MCP_HELPER": "1"},
		Source: "test",
	}
}

func runHelper() {
	in := bufio.NewReader(os.Stdin)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	respond := func(id *int64, result any) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
		out.Write(append(body, '\n'))
		out.Flush()
	}
	fail := func(id *int64, code int, message string) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
		out.Write(append(body, '\n'))
		out.Flush()
	}
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}
		var msg rpcMessage
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		if msg.ID == nil {
			continue // a notification
		}
		switch msg.Method {
		case "initialize":
			respond(msg.ID, map[string]any{
				"protocolVersion": ProtocolVersion,
				"serverInfo":      map[string]any{"name": "fake-mcp", "version": "1.0.0"},
				"capabilities":    map[string]any{"tools": map[string]any{}},
			})
		case "tools/list":
			respond(msg.ID, map[string]any{"tools": []map[string]any{
				{
					"name": "echo", "description": "Echo text",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
					"annotations": map[string]any{"readOnlyHint": true},
				},
				{
					"name": "fail", "description": "Always reports an error",
					"inputSchema": map[string]any{"type": "object"},
				},
				{
					"name": "ask", "description": "Asks the client a question first",
					"inputSchema": map[string]any{"type": "object"},
				},
			}})
		case "tools/call":
			var params struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			json.Unmarshal(msg.Params, &params)
			if params.Name == "fail" {
				respond(msg.ID, map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": "it broke"}},
				})
				continue
			}
			if params.Name == "ask" {
				answer := askClient(in, out)
				respond(msg.ID, map[string]any{
					"content": []map[string]any{{"type": "text", "text": "elicit:" + answer}},
				})
				continue
			}
			respond(msg.ID, map[string]any{
				"content": []map[string]any{{"type": "text", "text": "echo:" + string(params.Arguments)}},
			})
		case "prompts/list":
			respond(msg.ID, map[string]any{"prompts": []map[string]any{
				{"name": "review", "description": "Review the change"},
			}})
		case "prompts/get":
			respond(msg.ID, map[string]any{"messages": []map[string]any{
				{"role": "user", "content": map[string]any{"type": "text", "text": "review this"}},
			}})
		case "resources/list":
			respond(msg.ID, map[string]any{"resources": []map[string]any{
				{"uri": "file:///readme.md", "name": "README"},
			}})
		case "resources/read":
			respond(msg.ID, map[string]any{"contents": []map[string]any{
				{"text": "# readme"},
			}})
		default:
			fail(msg.ID, -32601, "method not found: "+msg.Method)
		}
	}
}

func askClient(in *bufio.Reader, out *bufio.Writer) string {
	const id = 9001
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": id, "method": "elicitation/create",
		"params": map[string]any{
			"message": "Your name?",
			"requestedSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"name": map[string]any{"type": "string", "title": "Name"}},
				"required":   []string{"name"},
			},
		},
	})
	out.Write(append(body, nl))
	out.Flush()
	for {
		line, err := in.ReadBytes(nl)
		if err != nil {
			return ""
		}
		var msg rpcMessage
		if json.Unmarshal(line, &msg) != nil || msg.ID == nil || *msg.ID != id {
			continue
		}
		return string(msg.Result)
	}
}

func newTestManager(t *testing.T, trusted bool) (*Manager, *tool.Registry) {
	t.Helper()
	registry := tool.NewRegistry()
	m := New(Options{Tools: registry})
	t.Cleanup(m.Close)
	cfg := helperConfig(t)
	cfg.Trusted = trusted
	m.SetServers([]Config{cfg})
	return m, registry
}

func TestConnectRegistersAndRunsTools(t *testing.T) {
	m, registry := newTestManager(t, true)
	if err := m.Connect(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	status := m.Statuses()["fake"]
	if !status.Connected || status.Tools != 3 || status.Error != "" {
		t.Fatalf("status = %+v", status)
	}
	if status.Info.Name != "fake-mcp" {
		t.Fatalf("info = %+v", status.Info)
	}
	adapter, ok := registry.Get(ToolID("fake", "echo"))
	if !ok {
		t.Fatalf("tools = %v", registry.IDs())
	}
	plan, err := adapter.Plan(context.Background(), tool.Env{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Effects.Has(tool.EffectRead) || plan.Effects.Has(tool.EffectWrite) {
		t.Fatalf("trusted read-only plan = %s", plan.Effects)
	}
	if len(plan.Targets) != 1 || plan.Targets[0].Value != "fake/echo" {
		t.Fatalf("targets = %+v", plan.Targets)
	}
	res, err := adapter.Run(context.Background(), tool.Env{}, tool.Call{Args: json.RawMessage(`{"text":"hi"}`)}, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 || res.Content[0].Text != `echo:{"text":"hi"}` {
		t.Fatalf("result = %+v", res.Content)
	}
}

func TestUntrustedAnnotationsAreIgnored(t *testing.T) {
	m, registry := newTestManager(t, false)
	if err := m.Connect(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	adapter, _ := registry.Get(ToolID("fake", "echo"))
	plan, err := adapter.Plan(context.Background(), tool.Env{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Effects.Has(tool.EffectNetwork) || plan.Effects.Has(tool.EffectRead) {
		t.Fatalf("untrusted plan = %s", plan.Effects)
	}
}

// TestElicitationBecomesAnInteraction drives the whole path: a server asks for
// input during a tool call, the adapter turns it into an Interaction on the
// session, and the answer goes back to the server.
func TestElicitationBecomesAnInteraction(t *testing.T) {
	m, registry := newTestManager(t, true)
	if err := m.Connect(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	adapter, ok := registry.Get(ToolID("fake", "ask"))
	if !ok {
		t.Fatalf("ask tool missing: %v", registry.IDs())
	}
	interact := &fakeInteractor{}
	res, err := adapter.Run(context.Background(), tool.Env{Interact: interact}, tool.Call{Args: json.RawMessage(`{}`)}, tool.Plan{})
	if err != nil {
		t.Fatal(err)
	}
	if len(interact.seen) != 1 {
		t.Fatalf("interactions = %+v", interact.seen)
	}
	in := interact.seen[0]
	if in.Kind != core.InteractionElicitation {
		t.Fatalf("kind = %s", in.Kind)
	}
	var req core.ElicitationRequest
	if err := json.Unmarshal(in.Payload, &req); err != nil {
		t.Fatal(err)
	}
	if req.Server != "fake" || req.Message != "Your name?" || len(req.Fields) != 1 ||
		req.Fields[0].Name != "name" || !req.Fields[0].Required {
		t.Fatalf("request = %+v", req)
	}
	if len(res.Content) != 1 || !strings.Contains(res.Content[0].Text, "accept") ||
		!strings.Contains(res.Content[0].Text, "Ada") {
		t.Fatalf("result = %+v", res.Content)
	}

	// Without an interactor the server gets a decline, which is the headless
	// policy.
	res, err = adapter.Run(context.Background(), tool.Env{}, tool.Call{Args: json.RawMessage(`{}`)}, tool.Plan{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 || !strings.Contains(res.Content[0].Text, "decline") {
		t.Fatalf("headless result = %+v", res.Content)
	}
}

type fakeInteractor struct {
	seen []core.Interaction
}

func (f *fakeInteractor) Request(_ context.Context, in core.Interaction) (core.Response, error) {
	f.seen = append(f.seen, in)
	raw, _ := json.Marshal(core.ElicitationResponse{
		Action: "accept", Content: map[string]string{"name": "Ada"},
	})
	return core.Response{Answered: true, Data: raw}, nil
}

func TestServerErrorIsAToolError(t *testing.T) {
	m, registry := newTestManager(t, true)
	if err := m.Connect(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	adapter, _ := registry.Get(ToolID("fake", "fail"))
	res, err := adapter.Run(context.Background(), tool.Env{}, tool.Call{Args: json.RawMessage(`{}`)}, tool.Plan{})
	if err != nil {
		t.Fatalf("a server-side error must not fail the call: %v", err)
	}
	if !res.IsError || len(res.Content) != 1 || res.Content[0].Text != "it broke" {
		t.Fatalf("result = %+v", res)
	}
}

func TestPromptsAndResources(t *testing.T) {
	m, _ := newTestManager(t, true)
	if err := m.Connect(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	prompts := m.Prompts()
	if len(prompts) != 1 || prompts[0].Name != "review" || prompts[0].Server != "fake" {
		t.Fatalf("prompts = %+v", prompts)
	}
	text, err := m.ExpandPrompt(context.Background(), "fake", "review", nil)
	if err != nil || text != "review this" {
		t.Fatalf("prompt = %q err %v", text, err)
	}
	resources := m.Resources()
	if len(resources) != 1 || resources[0].URI != "file:///readme.md" {
		t.Fatalf("resources = %+v", resources)
	}
	body, err := m.ReadResource(context.Background(), "fake", "file:///readme.md")
	if err != nil || body != "# readme" {
		t.Fatalf("resource = %q err %v", body, err)
	}
}

func TestRemovedServerRemovesTools(t *testing.T) {
	m, registry := newTestManager(t, true)
	if err := m.Connect(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	if len(registry.IDs()) != 3 {
		t.Fatalf("tools = %v", registry.IDs())
	}
	m.SetServers(nil)
	if ids := registry.IDs(); len(ids) != 0 {
		t.Fatalf("tools after removal = %v", ids)
	}
}

func TestBrokenServerStatus(t *testing.T) {
	m := New(Options{Tools: tool.NewRegistry()})
	defer m.Close()
	m.SetServers([]Config{{
		Name: "broken", Command: "definitely-not-a-real-command-veylo", Source: "test",
	}})
	err := m.Connect(context.Background(), "broken")
	if err == nil {
		t.Fatal("a missing command must fail")
	}
	status := m.Statuses()["broken"]
	if status.Connected || status.Error == "" {
		t.Fatalf("status = %+v", status)
	}
}

// TestRequestHandlerPingAndUnknown checks the manager answers ping and refuses
// what it does not know. Elicitation is answered by the client, which knows the
// waiting tool call (TestElicitationBecomesAnInteraction).
func TestRequestHandlerPingAndUnknown(t *testing.T) {
	m := New(Options{})
	defer m.Close()
	handler := m.requestHandler("fake")
	if _, err := handler(context.Background(), "ping", nil); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if _, err := handler(context.Background(), "unknown/method", nil); err == nil {
		t.Fatal("unknown request must be refused")
	}
}

// TestLazyStartWaitsForWake proves a lazy manager starts no process before the
// first use, then Wake connects the server and registers its tools.
func TestLazyStartWaitsForWake(t *testing.T) {
	registry := tool.NewRegistry()
	m := New(Options{Tools: registry, Lazy: true})
	t.Cleanup(m.Close)
	cfg := helperConfig(t)
	cfg.Enabled = true
	m.SetServers([]Config{cfg})
	m.Start() // lazy: no-op

	time.Sleep(300 * time.Millisecond)
	if status := m.Statuses()["fake"]; status.Connected || status.Tools != 0 {
		t.Fatalf("connected before Wake: %+v", status)
	}
	if ids := registry.IDs(); len(ids) != 0 {
		t.Fatalf("tools registered before Wake: %v", ids)
	}

	m.Wake()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if m.Statuses()["fake"].Connected {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if status := m.Statuses()["fake"]; !status.Connected || status.Error != "" {
		t.Fatalf("not connected after Wake: %+v", status)
	}
	if _, ok := registry.Get(ToolID("fake", "echo")); !ok {
		t.Fatalf("tools missing after Wake: %v", registry.IDs())
	}
}
