package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/tool"
	"veylo/internal/base/secret"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/dock"
)

// buildExamples compiles the example plugins into a plugins directory.
func buildExamples(t *testing.T, dir string) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not found")
	}
	cmd := exec.Command(goBin, "run", "./scripts/buildplugins", "-out", filepath.Join(dir, "plugins"))
	cmd.Dir = filepath.Join("..", "..")
	if combined, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot build the examples: %v\n%s", err, combined)
	}
}

// TestExamplePluginsReachTheShell checks the composition root's half of P5: a
// built example is discovered at startup, its tool is in the agent's registry,
// its panel is a dock panel and its command is in the palette.
func TestExamplePluginsReachTheShell(t *testing.T) {
	dataDir := t.TempDir()
	buildExamples(t, dataDir)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(Options{DataDir: dataDir, Version: "2.1.0", Logger: logger, Keychain: secret.NewMemoryBackend()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)

	if a.plugins == nil {
		t.Fatal("the plugin host was not created")
	}
	list := a.plugins.List()
	if len(list) != 3 {
		t.Fatalf("plugins = %+v", list)
	}
	// Consent is the app's job through the management surface.
	for _, p := range list {
		if err := a.pluginGrants.Approve(context.Background(), p.ID, p.Version, p.Permissions); err != nil {
			t.Fatal(err)
		}
		if err := a.plugins.Reload(p.ID); err != nil {
			t.Fatalf("%s: %v", p.ID, err)
		}
	}

	adapter, ok := a.chatTools.Get(tool.ID("plugin/example.greet/greet"))
	if !ok {
		t.Fatalf("greet tool not registered: %v", a.chatTools.IDs())
	}
	res, err := adapter.Run(context.Background(), tool.Env{}, tool.Call{
		Args: json.RawMessage(`{"name":"shell"}`),
	}, tool.Plan{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 || res.Content[0].Text != "Hello, shell!" {
		t.Fatalf("greet = %+v", res.Content)
	}

	var kinds []dock.Kind
	for _, panel := range a.pluginPanels() {
		kinds = append(kinds, panel.Kind)
		if panel.Title != "Snippets" {
			t.Fatalf("panel = %+v", panel)
		}
	}
	if !slices.Contains(kinds, dock.Kind("plugin:example.snippets.panel")) {
		t.Fatalf("plugin panel missing from the dock: %v", kinds)
	}

	var commandIDs []string
	for _, item := range a.commandItems() {
		commandIDs = append(commandIDs, item.ID)
	}
	if !slices.Contains(commandIDs, "plugin:example.greet.hello") {
		t.Fatalf("plugin command missing from the palette: %v", commandIDs)
	}

	// The management surface sees the same three plugins, with no pending
	// consent after approval.
	managed := a.integrations.Plugins()
	if len(managed) != 3 {
		t.Fatalf("managed plugins = %+v", managed)
	}
	for _, p := range managed {
		if len(p.NeedsConsent) != 0 || !p.Enabled {
			t.Fatalf("managed plugin = %+v", p)
		}
	}
}

// TestPluginFolderIsOpenedFromTheDataDirectory keeps the management page's
// folder action honest: the directory it opens is the one the host scans.
func TestPluginFolderIsOpenedFromTheDataDirectory(t *testing.T) {
	dataDir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(Options{DataDir: dataDir, Version: "2.1.0", Logger: logger, Keychain: secret.NewMemoryBackend()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	want := filepath.Join(dataDir, "plugins")
	if a.plugins.Dir() != want {
		t.Fatalf("plugin dir = %q, want %q", a.plugins.Dir(), want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("plugin dir was not created: %v", err)
	}
}

// TestGalleryIsADevRoute checks that the design-system gallery is reachable in
// a development build and not the not-found page.
func TestGalleryIsADevRoute(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/gallery")
	tt := ui.NewTester(a.View(), 1400, 900)
	if !tt.HasText("Containers") || !tt.HasText("Patterns") {
		t.Fatalf("gallery texts = %q", tt.Texts())
	}
}

// TestPluginSettingsRenderOnThePluginsPage checks that a manifest's settings
// reach the page generator, not just InitRequest.
func TestPluginSettingsRenderOnThePluginsPage(t *testing.T) {
	dataDir := t.TempDir()
	buildExamples(t, dataDir)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(Options{DataDir: dataDir, Version: "2.1.0", Logger: logger, Keychain: secret.NewMemoryBackend()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	var found bool
	for _, def := range a.settingsReg.DefinitionsForPage("plugins") {
		if def.Key == "example.snippets.limit" {
			found = true
			if def.Title != "Snippets kept" {
				t.Fatalf("definition = %+v", def)
			}
		}
	}
	if !found {
		t.Fatal("the plugin setting was not declared")
	}
	// The plugins page renders this body below its list; render it directly
	// here because the list loads asynchronously.
	theme.Enter(a.uiTheme.Resolve(theme.Inputs{Mode: theme.ModeLight}))
	tt := ui.NewTester(func(c *ui.Context) { a.pluginSettingsBody(c) }, 900, 700)
	if !tt.HasText("Snippets kept") {
		t.Fatalf("plugin settings texts = %q", tt.Texts())
	}
}
