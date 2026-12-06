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
	"veylo/internal/contract"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/slot"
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
	if len(list) != 4 {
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

	// The panel reaches the dock through the shell.dock.panel slot, with the
	// source the registry assigned.
	var panelIDs []string
	var panelTitle string
	for _, panel := range a.slots.Contributions(contract.SlotDockPanel, a.slotContext()) {
		if panel.Source != slot.Plugin {
			continue
		}
		panelIDs = append(panelIDs, panel.ID)
		panelTitle = panel.Title
	}
	if !slices.Contains(panelIDs, "plugin.example.snippets.panel") {
		t.Fatalf("plugin panel missing from shell.dock.panel: %v", panelIDs)
	}
	if panelTitle != "Snippets" {
		t.Fatalf("panel title = %q", panelTitle)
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
	if len(managed) != 4 {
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

// TestEverySettingsSectionComesFromTheSlot checks that the settings navigation
// and pages have one source: the settings.page slot. Every section the nav can
// reach has a contribution, and no section renders from a hardcoded switch.
func TestEverySettingsSectionComesFromTheSlot(t *testing.T) {
	a := newTestApp(t)
	pages := a.slots.Contributions(contract.SlotSettingsPage, a.slotContext())
	if len(pages) < 10 {
		t.Fatalf("settings pages = %d", len(pages))
	}
	seen := map[string]bool{}
	for _, page := range pages {
		if page.Key == "" || page.Title == "" || page.Icon == "" {
			t.Fatalf("incomplete settings contribution: %+v", page)
		}
		if seen[page.Key] {
			t.Fatalf("settings section %s is contributed twice", page.Key)
		}
		seen[page.Key] = true
	}
	for _, section := range []string{
		"general", "appearance", "providers", "roles", "agent", "memory", "persona",
		"plugins", "skills", "mcp", "subagents", "capabilities", "proxy",
		"usage", "archived", "storage", "about",
	} {
		if !seen[section] {
			t.Errorf("section %s has no settings.page contribution", section)
		}
	}
	// The nav is built from the same contributions, grouped in declared order.
	var navTotal int
	for _, group := range a.settingsNavGroups() {
		navTotal += len(group)
	}
	if navTotal != len(pages) {
		t.Fatalf("nav shows %d of %d pages", navTotal, len(pages))
	}
}

// TestRoutePagesComeFromTheSlot checks the shell's page region: every route the
// app serves is a route.page contribution, with detail pages matched by a
// prefix key.
func TestRoutePagesComeFromTheSlot(t *testing.T) {
	a := newTestApp(t)
	keys := map[string]bool{}
	for _, page := range a.slots.Contributions(contract.SlotRoutePage, a.slotContext()) {
		keys[page.Key] = true
	}
	for _, key := range []string{"/", "/chat", "/chat/*", "/threads/*", "/settings/*", "/plugins", "/automations", "/workspace", "/review", "/terminal", "*"} {
		if !keys[key] {
			t.Errorf("route %s has no route.page contribution", key)
		}
	}
}

// TestSettingsSidebarComesFromTheSlot checks the settings navigation is drawn
// from the settings.page contributions and the chat sidebar steps aside.
func TestSettingsSidebarComesFromTheSlot(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/settings/general")
	tt := ui.NewTester(a.View(), 1200, 800)
	if !tt.HasText("返回") || !tt.HasText("通用") || !tt.HasText("外观") {
		t.Fatalf("settings sidebar texts = %q", tt.Texts())
	}
	if tt.HasText("项目") {
		t.Fatalf("the chat sidebar is still drawn next to settings: %q", tt.Texts())
	}
}
