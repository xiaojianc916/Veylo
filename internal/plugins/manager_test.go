package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"poietica/internal/domain"
	"poietica/internal/store"
	"poietica/internal/tools"
)

type fakeBridge struct {
	mu      sync.Mutex
	threads []domain.Thread
	logs    []string
}

func (b *fakeBridge) ListThreads() []domain.Thread { return b.threads }
func (b *fakeBridge) GetThread(id string) (domain.Thread, []domain.Message, error) {
	for _, t := range b.threads {
		if t.ID == id {
			return t, nil, nil
		}
	}
	return domain.Thread{}, nil, store.ErrNotFound
}
func (b *fakeBridge) CreateThread(title string) (domain.Thread, error) {
	t := domain.Thread{ID: "th_" + title, Title: title}
	b.threads = append(b.threads, t)
	return t, nil
}
func (b *fakeBridge) SendMessage(string, string) error { return nil }
func (b *fakeBridge) Notify(string, string)            {}
func (b *fakeBridge) Invalidate()                      {}
func (b *fakeBridge) Log(id, msg string) {
	b.mu.Lock()
	b.logs = append(b.logs, id+": "+msg)
	b.mu.Unlock()
}

func pluginDir(t *testing.T, id, manifest, js string) (root, dir string) {
	t.Helper()
	root = t.TempDir()
	dir = filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, dir
}

func newManager(t *testing.T, dir string, bridge Bridge) (*Manager, *store.Store, *tools.Registry) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "plugins.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	reg := tools.BuiltinRegistry()
	return New(dir, st, reg, bridge), st, reg
}

const demoManifest = `{
  "id": "demo",
  "name": "Demo",
  "version": "1.0.0",
  "entry": "main.js",
  "permissions": ["threads:read", "agent:tools", "ui:panel", "ui:commands", "storage", "events"]
}`

const demoJS = `
host.storage.set("loads", String(Number(host.storage.get("loads", "0")) + 1));
host.tools.register({name: "echo_text", description: "echo", safety: "read", parameters: {type: "object", properties: {text: {type: "string"}}}}, (args) => "echo:" + args.text);
host.commands.register("hello", "Hello", () => "hi from command");
host.ui.panel({id: "main", title: "Demo"}, (inputs) => ({
  type: "column",
  gap: 4,
  children: [
    {type: "heading", text: "Demo panel"},
    {type: "text", text: "threads=" + host.threads.list().length}
  ]
}));
host.actions.register("act", ({inputs}) => { host.storage.set("act", inputs.name || ""); });
host.events.on("tool.before", (e) => e.tool === "blocked" ? {deny: true, reason: "blocked by test"} : null);
`

func TestPluginLifecycle(t *testing.T) {
	root, _ := pluginDir(t, "demo", demoManifest, demoJS)
	bridge := &fakeBridge{threads: []domain.Thread{{ID: "th_1", Title: "One"}}}
	m, st, reg := newManager(t, root, bridge)
	m.LoadAll()

	list := m.List()
	if len(list) != 1 || !list[0].Loaded || list[0].Error != "" {
		t.Fatalf("list = %+v", list)
	}
	if list[0].Tools != 1 || list[0].Commands != 1 || list[0].Panels != 1 {
		t.Fatalf("contributions = %+v", list[0])
	}
	if v, ok := st.PluginValue("demo", "loads"); !ok || v != "1" {
		t.Fatalf("loads = %q, %v", v, ok)
	}

	tool, ok := reg.Get("echo_text")
	if !ok {
		t.Fatal("store echo tool not registered")
	}
	out, err := tool.Run(context.Background(), json.RawMessage(`{"text":"hi"}`), tools.Env{})
	if err != nil || out != "echo:hi" {
		t.Fatalf("tool = %q, %v", out, err)
	}
	if !tool.ReadOnly {
		t.Fatal("read safety did not map to a read-only tool")
	}

	out, err = m.RunCommand("demo", "hello")
	if err != nil || out != "hi from command" {
		t.Fatalf("command = %q, %v", out, err)
	}

	node, err := m.RenderPanel("demo", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if node.Type != "column" || node.Children[0].Text != "Demo panel" {
		t.Fatalf("panel = %+v", node)
	}
	if !strings.Contains(node.Children[1].Text, "threads=1") {
		t.Fatalf("panel text = %q", node.Children[1].Text)
	}

	if err := m.RunAction("demo", "main", "act", map[string]string{"name": "Ada"}); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.PluginValue("demo", "act"); v != "Ada" {
		t.Fatalf("action storage = %q", v)
	}

	hooks := m.Hooks("tool.before", map[string]any{"tool": "blocked"})
	if len(hooks) != 1 {
		t.Fatalf("hooks = %+v", hooks)
	}
	hm, _ := hooks[0].(map[string]any)
	if deny, _ := hm["deny"].(bool); !deny {
		t.Fatalf("hook result = %+v", hm)
	}

	if err := m.SetEnabled("demo", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get("echo_text"); ok {
		t.Fatal("disabling did not remove the tool")
	}
	if info := m.List()[0]; info.Enabled || info.Loaded {
		t.Fatalf("disabled info = %+v", info)
	}
	if err := m.SetEnabled("demo", true); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get("echo_text"); !ok {
		t.Fatal("enabling did not restore the tool")
	}
}

func TestPluginReloadAndPermissions(t *testing.T) {
	root, dir := pluginDir(t, "demo", demoManifest, demoJS)
	bridge := &fakeBridge{}
	m, _, _ := newManager(t, root, bridge)
	m.LoadAll()

	// Replace the entry: a reload must pick up new code and new tools.
	js2 := `
host.tools.register({name: "new_tool", description: "new", safety: "read", parameters: {type: "object", properties: {}}}, () => "new");
host.commands.register("hello", "Hello", () => "reloaded");
`
	if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte(js2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Reload("demo"); err != nil {
		t.Fatal(err)
	}
	out, err := m.RunCommand("demo", "hello")
	if err != nil || out != "reloaded" {
		t.Fatalf("reloaded command = %q, %v", out, err)
	}
	if _, ok := m.registry.Get("echo_text"); ok {
		t.Fatal("old tool survived reload")
	}
	if _, ok := m.registry.Get("new_tool"); !ok {
		t.Fatal("new tool missing after reload")
	}

	// A plugin that uses an ungranted API fails to load with a clear error.
	badRoot := t.TempDir()
	badDir := filepath.Join(badRoot, "bad")
	if err := os.MkdirAll(badDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "plugin.json"), []byte(`{"id":"bad","name":"Bad","entry":"main.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "main.js"), []byte(`host.storage.set("x","y")`), 0o644); err != nil {
		t.Fatal(err)
	}
	m2, _, _ := newManager(t, badRoot, bridge)
	m2.LoadAll()
	infos := m2.List()
	if len(infos) != 1 || infos[0].Loaded || !strings.Contains(infos[0].Error, "permission") {
		t.Fatalf("bad plugin = %+v", infos)
	}
}

func TestInvalidManifestAndNode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bad")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"Bad ID","entry":"main.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte(`1`), 0o644); err != nil {
		t.Fatal(err)
	}
	bridge := &fakeBridge{}
	m, _, _ := newManager(t, filepath.Dir(dir), bridge)
	m.LoadAll()
	infos := m.List()
	if len(infos) != 1 || infos[0].Error == "" {
		t.Fatalf("invalid manifest info = %+v", infos)
	}
	if _, err := decodeNode(map[string]any{"type": "script"}); err == nil {
		t.Fatal("unknown node type was accepted")
	}
	if _, err := decodeNode(map[string]any{"type": "column", "children": []any{map[string]any{"type": "text", "text": "ok"}}}); err != nil {
		t.Fatalf("valid tree rejected: %v", err)
	}
}

func TestSeedBundledDoesNotOverwrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugins")
	if err := SeedBundled(dir, "1.0.0"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hello-panel", "main.js")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("bundled plugin missing: %v", err)
	}
	if err := os.WriteFile(path, []byte("// edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SeedBundled(dir, "1.0.1"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "// edited\n" {
		t.Fatal("seeding overwrote a user edit")
	}
}
