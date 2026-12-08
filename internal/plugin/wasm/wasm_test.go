package wasm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "veylo/sdk/api"
	"veylo/sdk/uischema"
)

// buildFixture compiles the testdata plugin for wasip1. A machine without a Go
// toolchain that can target wasip1 skips the tests rather than failing them.
func buildFixture(t *testing.T) []byte {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not found")
	}
	out := filepath.Join(t.TempDir(), "fixture.wasm")
	cmd := exec.Command(goBin, "build", "-buildmode=c-shared", "-o", out, ".")
	cmd.Dir = filepath.Join("testdata", "fixture")
	cmd.Env = append(os.Environ(),
		"GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0", "GOFLAGS=-mod=mod")
	if combined, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot build the wasip1 fixture: %v\n%s", err, combined)
	}
	bin, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return bin
}

type fakeHost struct {
	mu   sync.Mutex
	logs []string
	kv   map[string]string
}

func newFakeHost() *fakeHost { return &fakeHost{kv: map[string]string{}} }

func (h *fakeHost) Handle(ctx context.Context, id, fn string, req []byte) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch fn {
	case sdk.HostLog:
		var in sdk.LogRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		h.logs = append(h.logs, id+":"+in.Message)
		return []byte("{}"), nil
	case sdk.HostKVSet:
		var in sdk.KVSetRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		h.kv[in.Key] = in.Value
		return []byte("{}"), nil
	case sdk.HostKVGet:
		var in sdk.KVGetRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		v, ok := h.kv[in.Key]
		return json.Marshal(sdk.KVGetResult{Value: v, Found: ok})
	case sdk.HostKVList:
		keys := make([]string, 0, len(h.kv))
		for k := range h.kv {
			keys = append(keys, k)
		}
		return json.Marshal(sdk.KVListResult{Keys: keys})
	}
	return nil, fmt.Errorf("unexpected host function %s", fn)
}

func newTestRuntime(t *testing.T, timeout time.Duration) *Runtime {
	t.Helper()
	rt, err := New(Options{CacheDir: t.TempDir(), Timeout: timeout})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	return rt
}

func TestInvokeToolsAndHostFunctions(t *testing.T) {
	bin := buildFixture(t)
	rt := newTestRuntime(t, 5*time.Second)
	host := newFakeHost()
	inst, err := rt.Instantiate(context.Background(), "fixture.echo", bin, host)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	ctx := context.Background()
	// The host activates a plugin with its identity and settings; the low-level
	// runtime only guarantees that veylo_init ran.
	if err := inst.Invoke(ctx, sdk.FnActivate, sdk.InitRequest{ID: "fixture.echo", Version: "1.0.0", Dir: "/p", DataDir: "/d"}, nil); err != nil {
		t.Fatal(err)
	}

	var echo sdk.ToolCallResult
	if err := inst.Invoke(ctx, sdk.FnToolCall, sdk.ToolCallRequest{
		Name: "echo", Args: json.RawMessage(`{"text":"hi"}`),
	}, &echo); err != nil {
		t.Fatal(err)
	}
	if echo.Text != "hi" {
		t.Fatalf("echo = %+v", echo)
	}

	var plan sdk.ToolPlanResult
	if err := inst.Invoke(ctx, sdk.FnToolPlan, sdk.ToolPlanRequest{Name: "echo", Args: json.RawMessage(`{}`)}, &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Effects) != 1 || plan.Effects[0] != sdk.EffectNetwork {
		t.Fatalf("plan = %+v", plan)
	}
	if len(plan.Targets) != 1 || plan.Targets[0].Value != "api.example.com" {
		t.Fatalf("targets = %+v", plan.Targets)
	}

	var kv sdk.ToolCallResult
	if err := inst.Invoke(ctx, sdk.FnToolCall, sdk.ToolCallRequest{Name: "kv"}, &kv); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(kv.Text, `"value":"value"`) || !strings.Contains(kv.Text, `"last"`) {
		t.Fatalf("kv = %s", kv.Text)
	}

	host.mu.Lock()
	logs := append([]string(nil), host.logs...)
	host.mu.Unlock()
	if len(logs) != 1 || logs[0] != "fixture.echo:activated fixture.echo" {
		t.Fatalf("logs = %v", logs)
	}
}

func TestPanelsHooksCommandsEvents(t *testing.T) {
	bin := buildFixture(t)
	rt := newTestRuntime(t, 5*time.Second)
	inst, err := rt.Instantiate(context.Background(), "fixture.echo", bin, newFakeHost())
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	ctx := context.Background()

	var panel sdk.PanelResult
	if err := inst.Invoke(ctx, sdk.FnPanelRender, sdk.PanelRenderRequest{
		Panel: "fixture.panel", Form: map[string]string{"name": "web"},
	}, &panel); err != nil {
		t.Fatal(err)
	}
	if panel.Title != "Fixture" || len(panel.Root.Children) != 3 {
		t.Fatalf("panel = %+v", panel)
	}
	if panel.Root.Children[1].ID != "name" || panel.Root.Children[2].Action == nil {
		t.Fatalf("form nodes = %+v", panel.Root.Children)
	}
	if out, problems := uischema.Validate(panel.Root); len(problems) != 0 || out.Type != uischema.Stack {
		t.Fatalf("panel fails validation: %v", problems)
	}

	var action sdk.PanelResult
	if err := inst.Invoke(ctx, sdk.FnPanelAction, sdk.PanelActionRequest{
		Panel: "fixture.panel", Node: "go", Form: map[string]string{"name": "web"},
	}, &action); err != nil {
		t.Fatal(err)
	}
	if action.Root.Text != "clicked go=web" {
		t.Fatalf("action = %+v", action)
	}

	var hook sdk.HookResult
	if err := inst.Invoke(ctx, sdk.FnHook, sdk.HookRequest{Event: "PreToolUse", Tool: "shell"}, &hook); err != nil {
		t.Fatal(err)
	}
	if hook.Decision != "ask" || hook.Context != "hook saw shell" {
		t.Fatalf("hook = %+v", hook)
	}

	var command sdk.CommandRunResult
	if err := inst.Invoke(ctx, sdk.FnCommandRun, sdk.CommandRunRequest{ID: "fixture.run"}, &command); err != nil {
		t.Fatal(err)
	}
	if command.Text != "ran" {
		t.Fatalf("command = %+v", command)
	}

	if out, err := inst.Call(ctx, sdk.FnEvent, sdk.EventRequest{Name: "tool.finished"}); err != nil || len(out) == 0 {
		t.Fatalf("event = %s err %v", out, err)
	}
}

func TestDeadlineKillsTheInstance(t *testing.T) {
	bin := buildFixture(t)
	rt := newTestRuntime(t, 250*time.Millisecond)
	inst, err := rt.Instantiate(context.Background(), "fixture.echo", bin, newFakeHost())
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	start := time.Now()
	err = inst.Invoke(context.Background(), sdk.FnToolCall, sdk.ToolCallRequest{Name: "spin"}, nil)
	if err == nil {
		t.Fatal("expected the deadline to fail the call")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("deadline took %v", elapsed)
	}
	if !inst.Broken() {
		t.Fatal("a timed-out instance must be marked broken")
	}
	if _, err := inst.Call(context.Background(), sdk.FnToolCall, sdk.ToolCallRequest{Name: "echo"}); err == nil {
		t.Fatal("a broken instance must refuse calls")
	}
}

func TestTrapIsReportedAndIsolated(t *testing.T) {
	bin := buildFixture(t)
	rt := newTestRuntime(t, 5*time.Second)
	inst, err := rt.Instantiate(context.Background(), "fixture.echo", bin, newFakeHost())
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	// An unknown tool makes the plugin return an error through the ABI; the
	// instance stays usable.
	if _, err := inst.Call(context.Background(), sdk.FnToolCall, sdk.ToolCallRequest{Name: "nope"}); err == nil {
		t.Fatal("unknown tool must fail")
	} else if !strings.Contains(err.Error(), "no tool") {
		t.Fatalf("error = %v", err)
	}
	var echo sdk.ToolCallResult
	if err := inst.Invoke(context.Background(), sdk.FnToolCall, sdk.ToolCallRequest{
		Name: "echo", Args: json.RawMessage(`{"text":"still here"}`),
	}, &echo); err != nil {
		t.Fatal(err)
	}
	if echo.Text != "still here" {
		t.Fatalf("echo after error = %q", echo.Text)
	}
}

func TestPanicTrapsOnlyTheCall(t *testing.T) {
	bin := buildFixture(t)
	rt := newTestRuntime(t, 5*time.Second)
	inst, err := rt.Instantiate(context.Background(), "fixture.panic", bin, newFakeHost())
	if err != nil {
		t.Fatal(err)
	}
	_, err = inst.Call(context.Background(), sdk.FnToolCall, sdk.ToolCallRequest{Name: "panic"})
	if err == nil {
		t.Fatal("a panic must surface as an error")
	}
	inst.Close()
	// A fresh instance works, so the crash did not poison the runtime.
	again, err := rt.Instantiate(context.Background(), "fixture.panic2", bin, newFakeHost())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var echo sdk.ToolCallResult
	if err := again.Invoke(context.Background(), sdk.FnToolCall, sdk.ToolCallRequest{
		Name: "echo", Args: json.RawMessage(`{"text":"after trap"}`),
	}, &echo); err != nil {
		t.Fatal(err)
	}
	if echo.Text != "after trap" {
		t.Fatalf("echo = %q", echo.Text)
	}
}

func TestRejectsNonPluginModule(t *testing.T) {
	rt := newTestRuntime(t, time.Second)
	if _, err := rt.Instantiate(context.Background(), "bad", []byte("not wasm"), newFakeHost()); err == nil {
		t.Fatal("garbage must not instantiate")
	}
	if _, err := rt.Instantiate(context.Background(), "empty", nil, newFakeHost()); err == nil {
		t.Fatal("an empty module must not instantiate")
	}
}

func TestReloadReusesTheCache(t *testing.T) {
	bin := buildFixture(t)
	dir := t.TempDir()
	rt, err := New(Options{CacheDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	for i := 0; i < 2; i++ {
		inst, err := rt.Instantiate(context.Background(), fmt.Sprintf("fixture.echo%d", i), bin, newFakeHost())
		if err != nil {
			t.Fatal(err)
		}
		inst.Close()
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("the compile cache directory is empty")
	}
}

func TestHostErrorSurfacesToThePlugin(t *testing.T) {
	bin := buildFixture(t)
	rt := newTestRuntime(t, 5*time.Second)
	inst, err := rt.Instantiate(context.Background(), "fixture.echo", bin, errorHost{})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	_, err = inst.Call(context.Background(), sdk.FnToolCall, sdk.ToolCallRequest{Name: "kv"})
	if err == nil || !strings.Contains(err.Error(), "denied by host") {
		t.Fatalf("error = %v", err)
	}
	if inst.Broken() {
		t.Fatal("a denied host call must not kill the instance")
	}
}

type errorHost struct{}

func (errorHost) Handle(context.Context, string, string, []byte) ([]byte, error) {
	return nil, errors.New("denied by host")
}
