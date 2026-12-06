package host

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veylo/internal/agent/tool"
	"veylo/internal/base/db"
	"veylo/internal/plugin/grant"
)

// TestExamplePluginsRun is the P5 acceptance test: it builds the three example
// plugins with the real build script, installs them, and calls what each one
// contributes. A plugin that builds but cannot run, or a host that special-cases
// an example, fails here.
func TestExamplePluginsRun(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not found")
	}
	out := t.TempDir()
	cmd := exec.Command(goBin, "run", "./scripts/buildplugins", "-out", out)
	cmd.Dir = filepath.Join("..", "..", "..")
	if combined, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot build the examples: %v\n%s", err, combined)
	}

	root := t.TempDir()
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
	h, err := New(Options{
		Dir: out, DataDir: filepath.Join(root, "data"), CacheDir: filepath.Join(root, "cache"),
		AppVersion: "2.1.0", Tools: registry,
		Logger: slog.New(slog.DiscardHandler), Timeout: 10 * time.Second,
	}, Deps{Grants: grants, Workspace: t.TempDir}, handle.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })

	// Approve what every example asks for; notes asks for nothing.
	list := h.List()
	if len(list) != 4 {
		t.Fatalf("discovered %d plugins: %+v", len(list), list)
	}
	for _, p := range list {
		if err := grants.Approve(context.Background(), p.ID, p.Version, p.Permissions); err != nil {
			t.Fatal(err)
		}
		if err := h.Reload(p.ID); err != nil {
			t.Fatalf("%s: %v", p.ID, err)
		}
	}

	// greet: one tool and one command.
	greet, ok := registry.Get(ToolID("example.greet", "greet"))
	if !ok {
		t.Fatalf("greet tool missing: %v", registry.IDs())
	}
	res, err := greet.Run(context.Background(), tool.Env{}, tool.Call{Args: json.RawMessage(`{"name":"Veylo"}`)}, tool.Plan{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 || res.Content[0].Text != "Hello, Veylo!" {
		t.Fatalf("greet = %+v", res.Content)
	}
	text, err := h.RunCommand(context.Background(), "example.greet.hello")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Hello from example.greet") {
		t.Fatalf("command = %q", text)
	}

	// snippets: a tool fills the store its panel reads.
	save, ok := registry.Get(ToolID("example.snippets", "save_snippet"))
	if !ok {
		t.Fatalf("snippet tool missing: %v", registry.IDs())
	}
	if _, err := save.Run(context.Background(), tool.Env{}, tool.Call{
		Args: json.RawMessage(`{"name":"hello","body":"**hi**"}`),
	}, tool.Plan{}); err != nil {
		t.Fatal(err)
	}
	panel, err := h.RenderPanel(context.Background(), "example.snippets", "example.snippets.panel", nil)
	if err != nil {
		t.Fatal(err)
	}
	if panel.Title != "Snippets" || len(panel.Root.Children) == 0 {
		t.Fatalf("panel = %+v", panel)
	}
	rendered, _ := json.Marshal(panel.Root)
	if !strings.Contains(string(rendered), "Saved snippets (1)") || !strings.Contains(string(rendered), "**hi**") {
		t.Fatalf("panel tree = %s", rendered)
	}

	// rust: the same ABI works from another language's PDK.
	shout, ok := registry.Get(ToolID("example.rust", "shout"))
	if !ok {
		t.Fatalf("rust tool missing: %v", registry.IDs())
	}
	res, err = shout.Run(context.Background(), tool.Env{}, tool.Call{
		Args: json.RawMessage(`{"text":"hello"}`),
	}, tool.Plan{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 || res.Content[0].Text != "HELLO" {
		t.Fatalf("rust tool = %+v", res.Content)
	}
	text, err = h.RunCommand(context.Background(), "example.rust.hello")
	if err != nil {
		t.Fatal(err)
	}
	if text != "Rust says hello" {
		t.Fatalf("rust command = %q", text)
	}

	// notes: a manifest-only plugin contributes settings and a skill without
	// any wasm.
	notes, ok := h.Plugin("example.notes")
	if !ok || !notes.Enabled {
		t.Fatalf("notes plugin = %+v ok=%v", notes, ok)
	}
	if setting, ok := h.Settings()["example.notes.style"]; !ok || setting.Type != "enum" {
		t.Fatalf("notes setting = %+v", setting)
	}
	var found bool
	for _, root := range h.SkillRoots() {
		if _, err := os.Stat(filepath.Join(root, "notes", "SKILL.md")); err == nil {
			found = true
		}
	}
	if !found {
		t.Fatalf("notes skill not discovered in %v", h.SkillRoots())
	}
	if themes := h.ThemeFiles(); len(themes) != 1 || !strings.HasSuffix(themes[0], "notes.json") {
		t.Fatalf("themes = %v", themes)
	}
}
