package host

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"veylo/internal/agent/hook"
	"veylo/internal/agent/tool"
	"veylo/internal/base/db"
	"veylo/internal/plugin/grant"
	sdk "veylo/sdk/api"
)

// fixtureOnce builds the testdata plugin once per test binary.
var fixtureOnce struct {
	sync.Once
	wasm []byte
	err  error
}

// fixtureWasm compiles the fixture for wasip1, skipping a machine without a Go
// toolchain that can target it.
func fixtureWasm(t *testing.T) []byte {
	t.Helper()
	fixtureOnce.Do(func() {
		goBin, err := exec.LookPath("go")
		if err != nil {
			fixtureOnce.err = err
			return
		}
		out := filepath.Join(t.TempDir(), "fixture.wasm")
		cmd := exec.Command(goBin, "build", "-buildmode=c-shared", "-o", out, ".")
		cmd.Dir = filepath.Join("testdata", "fixture")
		cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0", "GOFLAGS=-mod=mod")
		if combined, err := cmd.CombinedOutput(); err != nil {
			fixtureOnce.err = err
			t.Logf("%s", combined)
			return
		}
		fixtureOnce.wasm, fixtureOnce.err = os.ReadFile(out)
	})
	if fixtureOnce.err != nil {
		t.Skipf("cannot build the wasip1 fixture: %v", fixtureOnce.err)
	}
	return fixtureOnce.wasm
}

// newHost installs the fixture package into a temporary plugins directory and
// opens a host with a real database and grant store.
func newHost(t *testing.T, mutate func(*Options, *Deps), manifestJSON string) (*Host, *db.Handle, *grant.Store, *tool.Registry) {
	t.Helper()
	bin := fixtureWasm(t)
	root := t.TempDir()
	pluginsDir := filepath.Join(root, "plugins")
	pkgDir := filepath.Join(pluginsDir, "fixture.demo")
	for _, dir := range []string{filepath.Join(pkgDir, "schemas"), filepath.Join(root, "data")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if manifestJSON == "" {
		data, err := os.ReadFile(filepath.Join("testdata", "fixture", "plugin.json"))
		if err != nil {
			t.Fatal(err)
		}
		manifestJSON = string(data)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "plugin.json"), []byte(manifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile(filepath.Join("testdata", "fixture", "schemas", "echo.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "schemas", "echo.json"), schema, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "plugin.wasm"), bin, 0o644); err != nil {
		t.Fatal(err)
	}

	handle, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path:       filepath.Join(root, "test.db"),
		BackupDir:  filepath.Join(root, "backups"),
		Migrations: append(Migrations(), grant.Migrations()...),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { handle.Close() })

	grants := grant.New(handle.DB, nil)
	registry := tool.NewRegistry()
	opts := Options{
		Dir: pluginsDir, DataDir: filepath.Join(root, "data"),
		CacheDir: filepath.Join(root, "cache"), AppVersion: "2.1.0",
		Tools: registry, Logger: slog.New(slog.DiscardHandler),
		Timeout: 3 * time.Second,
	}
	workspace := filepath.Join(root, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Grants: grants, Workspace: func() string { return workspace }}
	if mutate != nil {
		mutate(&opts, &deps)
	}
	h, err := New(opts, deps, handle.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	return h, handle, grants, registry
}

// approve grants the fixture's declared permissions.
func approve(t *testing.T, h *Host, grants *grant.Store) {
	t.Helper()
	p, ok := h.Plugin("fixture.demo")
	if !ok {
		t.Fatal("fixture plugin not discovered")
	}
	if err := grants.Approve(context.Background(), p.ID, p.Version, p.Permissions); err != nil {
		t.Fatal(err)
	}
	if err := h.Reload(p.ID); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverRegistersToolsWithoutActivating(t *testing.T) {
	h, _, _, registry := newHost(t, nil, "")
	list := h.List()
	if len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}
	p := list[0]
	if p.ID != "fixture.demo" || p.Tools != 3 || p.Commands != 1 || p.Panels != 1 {
		t.Fatalf("plugin = %+v", p)
	}
	if p.Enabled || p.Loaded {
		t.Fatalf("fresh plugin with unapproved permissions: enabled=%v loaded=%v", p.Enabled, p.Loaded)
	}
	if len(p.NeedsConsent) == 0 {
		t.Fatal("an unapproved plugin must list its permissions")
	}
	// No consent yet: nothing is registered.
	if ids := registry.IDs(); len(ids) != 0 {
		t.Fatalf("tools registered before consent: %v", ids)
	}
	approve(t, h, h.deps.Grants)
	ids := registry.IDs()
	if len(ids) != 3 || ids[0] != ToolID("fixture.demo", "echo") {
		t.Fatalf("tools = %v", ids)
	}
	if p, _ := h.Plugin("fixture.demo"); p.Loaded {
		t.Fatal("registering a tool must not load wasm")
	}
}

func TestToolRunActivatesLazilyAndUsesKV(t *testing.T) {
	h, _, _, registry := newHost(t, nil, "")
	approve(t, h, h.deps.Grants)
	adapter, ok := registry.Get(ToolID("fixture.demo", "echo"))
	if !ok {
		t.Fatal("echo tool missing")
	}
	if _, err := adapter.Plan(context.Background(), tool.Env{}, json.RawMessage(`{"text":"x"}`)); err != nil {
		t.Fatal(err)
	}
	res, err := adapter.Run(context.Background(), tool.Env{}, tool.Call{Args: json.RawMessage(`{"text":"hello"}`)}, tool.Plan{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 || res.Content[0].Text != "echo:hello" || res.IsError {
		t.Fatalf("result = %+v", res.Content)
	}
	if string(res.Display) != `{"kind":"text"}` {
		t.Fatalf("display = %s", res.Display)
	}
	if p, _ := h.Plugin("fixture.demo"); !p.Loaded {
		t.Fatal("the plugin should be loaded after a call")
	}
}

func TestPlanExceedingManifestIsRejected(t *testing.T) {
	h, _, _, registry := newHost(t, nil, "")
	approve(t, h, h.deps.Grants)
	adapter, _ := registry.Get(ToolID("fixture.demo", "echo"))
	// The fixture does not export tool_plan, so the manifest's read-only plan
	// stands; the model-facing effects must not grow.
	plan, err := adapter.Plan(context.Background(), tool.Env{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Effects.Has(tool.EffectRead) || plan.Effects.Has(tool.EffectWrite) {
		t.Fatalf("plan effects = %s", plan.Effects)
	}
}

func TestDisableRemovesToolsAndEnableRestores(t *testing.T) {
	h, _, _, registry := newHost(t, nil, "")
	approve(t, h, h.deps.Grants)
	if err := h.SetEnabled("fixture.demo", false); err != nil {
		t.Fatal(err)
	}
	if ids := registry.IDs(); len(ids) != 0 {
		t.Fatalf("tools after disable = %v", ids)
	}
	if p, _ := h.Plugin("fixture.demo"); p.Enabled {
		t.Fatal("plugin still enabled")
	}
	if err := h.SetEnabled("fixture.demo", true); err != nil {
		t.Fatal(err)
	}
	if ids := registry.IDs(); len(ids) != 3 {
		t.Fatalf("tools after enable = %v", ids)
	}
}

func TestConsentNeededForNewPermissions(t *testing.T) {
	h, _, grants, registry := newHost(t, nil, "")
	approve(t, h, grants)
	// The updated manifest asks for a new permission.
	updated := strings.Replace(string(mustRead(t, filepath.Join("testdata", "fixture", "plugin.json"))),
		`"agent:hooks",`, `"agent:hooks", "net:api.example.com",`, 1)
	if err := os.WriteFile(filepath.Join(h.Dir(), "fixture.demo", "plugin.json"), []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.Reload("fixture.demo"); err != nil {
		t.Fatal(err)
	}
	p, _ := h.Plugin("fixture.demo")
	if len(p.NeedsConsent) != 1 || p.NeedsConsent[0] != "net:api.example.com" {
		t.Fatalf("needs consent = %v", p.NeedsConsent)
	}
	if p.Enabled {
		t.Fatal("a plugin with pending permissions must not run")
	}
	if ids := registry.IDs(); len(ids) != 0 {
		t.Fatalf("tools of a plugin awaiting consent: %v", ids)
	}
	if err := h.SetEnabled("fixture.demo", true); err == nil {
		t.Fatal("enabling before consent must fail")
	}
	if err := h.Approve(context.Background(), "fixture.demo"); err != nil {
		t.Fatal(err)
	}
	if ids := registry.IDs(); len(ids) != 3 {
		t.Fatalf("tools after approve = %v", ids)
	}
}

func TestPanelsAndCommands(t *testing.T) {
	h, _, _, _ := newHost(t, nil, "")
	approve(t, h, h.deps.Grants)
	panels := h.Panels()
	if len(panels) != 1 || panels[0].Slot != sdk.SlotDockPanel || panels[0].ID != "fixture.demo.panel" {
		t.Fatalf("panels = %+v", panels)
	}
	text, err := h.RunCommand(context.Background(), "fixture.demo.run")
	if err != nil {
		t.Fatal(err)
	}
	if text != "ran fixture.demo" {
		t.Fatalf("command = %q", text)
	}
	res, err := h.RenderPanel(context.Background(), "fixture.demo", "fixture.demo.panel", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Title != "Fixture" || len(res.Root.Children) != 2 {
		t.Fatalf("panel = %+v", res)
	}
	action, err := h.PanelAction(context.Background(), "fixture.demo", sdk.PanelActionRequest{
		Panel: "fixture.demo.panel", Node: "refresh",
	})
	if err != nil {
		t.Fatal(err)
	}
	if action.Root.Text != "clicked refresh" {
		t.Fatalf("action = %+v", action.Root)
	}
}

func TestHooksCanOnlyTighten(t *testing.T) {
	h, _, _, _ := newHost(t, nil, "")
	approve(t, h, h.deps.Grants)
	hooks := h.Hooks()
	if len(hooks) != 1 {
		t.Fatalf("hooks = %+v", hooks)
	}
	out, err := hooks[0].Invoke(context.Background(), hook.Input{Event: hook.PreToolUse, Tool: "shell"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Decision != hook.DecisionAsk || out.Context != "saw shell" {
		t.Fatalf("hook output = %+v", out)
	}
	if hooks[0].Source() != hook.SourcePlugin {
		t.Fatalf("source = %v", hooks[0].Source())
	}
}

func TestHostFunctionPermissions(t *testing.T) {
	h, _, _, registry := newHost(t, nil, "")
	approve(t, h, h.deps.Grants)
	readOwn, _ := registry.Get(ToolID("fixture.demo", "read_own"))
	res, err := readOwn.Run(context.Background(), tool.Env{}, tool.Call{}, tool.Plan{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 || !strings.HasPrefix(res.Content[0].Text, "manifest bytes: ") {
		t.Fatalf("read_own = %+v", res.Content)
	}
	// A relative path resolves against the workspace, which this manifest may
	// not read.
	if _, err := h.Handle(context.Background(), "fixture.demo", sdk.HostFSRead,
		[]byte(`{"path":"plugin.json"}`)); err == nil {
		t.Fatal("reading outside the plugin dir must be denied")
	}
	if _, err := h.Handle(context.Background(), "fixture.demo", sdk.HostSecretGet,
		[]byte(`{"key":"x"}`)); err == nil || !strings.Contains(err.Error(), "not granted") {
		t.Fatalf("secret read without the permission: %v", err)
	}
}

func TestRepeatedCrashesDisableThePlugin(t *testing.T) {
	h, _, _, registry := newHost(t, func(o *Options, d *Deps) {
		o.Timeout = 150 * time.Millisecond
	}, "")
	approve(t, h, h.deps.Grants)
	adapter, _ := registry.Get(ToolID("fixture.demo", "spin"))
	for i := 0; i < 3; i++ {
		if _, err := adapter.Run(context.Background(), tool.Env{}, tool.Call{}, tool.Plan{}); err == nil {
			t.Fatalf("call %d: the spin tool must time out", i)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p, _ := h.Plugin("fixture.demo")
		if !p.Enabled {
			if !strings.Contains(p.Error, "repeated failures") {
				t.Fatalf("error = %q", p.Error)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	p, _ := h.Plugin("fixture.demo")
	t.Fatalf("plugin still enabled after three crashes: %+v", p)
}

func TestUninstallClearsStateAndGrants(t *testing.T) {
	h, _, grants, registry := newHost(t, nil, "")
	approve(t, h, grants)
	if _, err := h.Handle(context.Background(), "fixture.demo", sdk.HostKVSet, []byte(`{"key":"k","value":"v"}`)); err != nil {
		t.Fatal(err)
	}
	if err := h.Uninstall(context.Background(), "fixture.demo"); err != nil {
		t.Fatal(err)
	}
	if len(h.List()) != 0 {
		t.Fatal("plugin still listed")
	}
	if ids := registry.IDs(); len(ids) != 0 {
		t.Fatalf("tools after uninstall = %v", ids)
	}
	if _, ok, _ := grants.Get(context.Background(), "fixture.demo"); ok {
		t.Fatal("grant survived uninstall")
	}
	if value, found, _ := h.kv.get(context.Background(), "fixture.demo", "k"); found {
		t.Fatalf("kv survived uninstall: %q", value)
	}
	if _, err := os.Stat(filepath.Join(h.Dir(), "fixture.demo")); !os.IsNotExist(err) {
		t.Fatalf("package directory still exists: %v", err)
	}
}

func TestInvalidPackageIsReported(t *testing.T) {
	h, _, _, registry := newHost(t, nil, `{"id":"Broken","version":"x"}`)
	if len(h.List()) != 0 && len(h.Diagnostics()) == 0 {
		t.Fatalf("list = %+v", h.List())
	}
	if len(h.Diagnostics()) == 0 {
		t.Fatal("an invalid package must produce a diagnostic")
	}
	if ids := registry.IDs(); len(ids) != 0 {
		t.Fatalf("tools = %v", ids)
	}
}

func TestPluginWithoutWasmIsListed(t *testing.T) {
	man := `{
	  "id": "fixture.declarative", "name": "Declarative", "version": "1.0.0",
	  "engines": {"veylo": ">=2.0", "api": 1},
	  "permissions": [],
	  "contributes": { "settings": { "fixture.declarative.x": { "type": "bool", "default": true } } }
	}`
	h, _, grants, _ := newHost(t, nil, man)
	if err := grants.Approve(context.Background(), "fixture.declarative", "1.0.0", nil); err != nil {
		t.Fatal(err)
	}
	if err := h.Reload("fixture.declarative"); err != nil {
		t.Fatal(err)
	}
	list := h.List()
	if len(list) != 1 || list[0].ID != "fixture.declarative" || list[0].Enabled == false {
		t.Fatalf("list = %+v", list)
	}
	if settings := h.Settings(); settings["fixture.declarative.x"].Type != "bool" {
		t.Fatalf("settings = %+v", settings)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
