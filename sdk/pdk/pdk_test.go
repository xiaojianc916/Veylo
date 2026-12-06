package pdk

import (
	"encoding/json"
	"strings"
	"testing"

	"veylo/sdk/api"
	"veylo/sdk/uischema"
)

// TestInvokeTool exercises the dispatch the wasm exports use, on the host so a
// handler can be tested without a runtime.
func TestInvokeTool(t *testing.T) {
	OnTool("add", func(ctx Context, args json.RawMessage) (*api.ToolCallResult, error) {
		var in struct{ A, B int }
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, err
		}
		return &api.ToolCallResult{Text: itoa(in.A + in.B)}, nil
	})
	init, _ := json.Marshal(api.InitRequest{ID: "test.add", Version: "1.0.0", Dir: "/p"})
	if _, err := Invoke(api.FnActivate, init); err != nil {
		t.Fatal(err)
	}
	out, err := Invoke(api.FnToolCall, mustJSON(t, api.ToolCallRequest{Name: "add", Args: json.RawMessage(`{"A":2,"B":3}`)}))
	if err != nil {
		t.Fatal(err)
	}
	var res api.ToolCallResult
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	if res.Text != "5" {
		t.Fatalf("text = %q", res.Text)
	}
	if _, err := Invoke(api.FnToolCall, mustJSON(t, api.ToolCallRequest{Name: "missing"})); err == nil {
		t.Fatal("missing tool must fail")
	}
}

// TestInvokeHooksMergesStrictest checks the local precedence: a deny beats an
// allow even when it was registered first.
func TestInvokeHooksMergesStrictest(t *testing.T) {
	OnHook("PreToolUse", func(Context, api.HookRequest) (*api.HookResult, error) {
		return &api.HookResult{Decision: "deny", Reason: "no"}, nil
	})
	OnHook("PreToolUse", func(Context, api.HookRequest) (*api.HookResult, error) {
		return &api.HookResult{Decision: "allow", Context: "note"}, nil
	})
	out, err := Invoke(api.FnHook, mustJSON(t, api.HookRequest{Event: "PreToolUse", Tool: "shell"}))
	if err != nil {
		t.Fatal(err)
	}
	var res api.HookResult
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	if res.Decision != "deny" || res.Reason != "no" || res.Context != "note" {
		t.Fatalf("merged = %+v", res)
	}
}

// TestInvokePanelAction checks that a panel action returns the handler's raw
// JSON, which is how a panel answers with a replacement tree.
func TestInvokePanelAction(t *testing.T) {
	OnPanel("test.panel", func(Context, api.PanelRenderRequest) (*api.PanelResult, error) {
		return &api.PanelResult{Title: "T", Root: uischema.Node{Type: uischema.Text, Text: "hi"}}, nil
	})
	OnPanelAction("test.panel", func(_ Context, req api.PanelActionRequest) ([]byte, error) {
		return mustJSON(t, api.PanelResult{
			Root: uischema.Node{Type: uischema.Text, Text: "clicked " + req.Node},
		}), nil
	})
	render, err := Invoke(api.FnPanelRender, mustJSON(t, api.PanelRenderRequest{Panel: "test.panel"}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(render), `"hi"`) {
		t.Fatalf("render = %s", render)
	}
	action, err := Invoke(api.FnPanelAction, mustJSON(t, api.PanelActionRequest{Panel: "test.panel", Node: "go"}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(action), "clicked go") {
		t.Fatalf("action = %s", action)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}
