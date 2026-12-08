package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"


	

	"veylo/internal/ui/uitest"

	"veylo/internal/features/integrations"
	integrationsview "veylo/internal/features/integrations/view"
	"veylo/internal/features/preferences"
)

func waitIntegrations(t *testing.T, a *App, section string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if a.int.Loaded[section] && !a.int.Loading[section] {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("integrations %q did not load", section)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationsPagesUseNewModule(t *testing.T) {
	a := newTestApp(t)
	workspace := t.TempDir()
	writeFile(t, filepath.Join(workspace, ".veylo", "skills", "review", "SKILL.md"), `---
name: review
description: Review a workspace change
tools: read_file
---
Read the diff.
`)
	writeFile(t, filepath.Join(workspace, ".veylo", "agents", "tester.md"), `---
name: tester
description: Runs the test suite
model: fast
mode: plan
---
You test things.
`)
	writeFile(t, filepath.Join(a.paths.Dir, "skills", "deploy", "SKILL.md"), `---
name: deploy
description: Ship the app
---
Ship it.
`)
	if err := a.settingsStore.SetUser(context.Background(), preferences.KeyWorkspace, workspace); err != nil {
		t.Fatalf("set workspace: %v", err)
	}
	a.preferencesChanged(preferences.KeyWorkspace)
	if _, err := a.integrations.SaveMCPServer(context.Background(), integrations.MCPServer{
		Name: "github", Command: "npx", Args: []string{"-y", "server"}, Enabled: true,
	}); err != nil {
		t.Fatalf("save mcp: %v", err)
	}

	a.refreshIntegrations("skills")
	waitIntegrations(t, a, "skills")
	a.router.Push("/settings/skills")
	tt := uitest.New(t, a.View(), 1280, 900)
	for _, want := range []string{"技能", "review", "deploy", "Review a workspace change", "工作区", "用户"} {
		if !tt.HasText(want) {
			t.Errorf("skills missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("启用技能 deploy"); err != nil {
		t.Fatalf("Click skill toggle: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		skills, _ := a.integrations.ListSkills(context.Background(), workspace)
		done := false
		for _, skill := range skills {
			if skill.Name == "deploy" && !skill.Enabled {
				done = true
			}
		}
		if done {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	a.refreshIntegrations("mcp")
	waitIntegrations(t, a, "mcp")
	a.router.Push("/settings/mcp")
	tt.Frame()
	for _, want := range []string{"MCP", "github", "等待确认", "添加服务器"} {
		if !tt.HasText(want) {
			t.Errorf("mcp missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("添加服务器"); err != nil {
		t.Fatalf("Click add server: %v", err)
	}
	tt.Frame()
	if !tt.HasText("添加 MCP 服务器") || !tt.HasText("服务器名称") {
		t.Fatalf("mcp form missing: %q", tt.Texts())
	}

	a.refreshIntegrations("subagents")
	waitIntegrations(t, a, "subagents")
	a.router.Push("/settings/subagents")
	tt.Frame()
	for _, want := range []string{"子代理", "Explore", "tester", "内置", "工作区", "Runs the test suite"} {
		if !tt.HasText(want) {
			t.Errorf("subagents missing %q in %q", want, tt.Texts())
		}
	}

	a.refreshIntegrations("plugins")
	waitIntegrations(t, a, "plugins")
	a.router.Push("/settings/plugins")
	tt.Frame()
	for _, want := range []string{"插件", "运行时插件", "未安装插件"} {
		if !tt.HasText(want) {
			t.Errorf("plugins missing %q in %q", want, tt.Texts())
		}
	}
}

func TestSaveMCPForm(t *testing.T) {
	a := newTestApp(t)
	a.saveMCP(integrationsview.MCPFormValues{
		Name: "local", Command: "local-mcp", Args: "--stdio\n--verbose",
		Env: "TOKEN=abc\nMODE=test", Enabled: true,
	})
	deadline := time.Now().Add(3 * time.Second)
	var servers []integrations.MCPServer
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		servers, _ = a.integrations.ListMCPServers(context.Background())
		if len(servers) == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(servers) != 1 {
		t.Fatalf("servers = %+v", servers)
	}
	server := servers[0]
	if server.Name != "local" || server.Command != "local-mcp" || len(server.Args) != 2 ||
		server.Env["TOKEN"] != "abc" || server.Env["MODE"] != "test" {
		t.Fatalf("server = %+v", server)
	}
	// A malformed environment line is rejected before touching the database.
	a.int.View.MCPFormOpen.Set(true)
	a.saveMCP(integrationsview.MCPFormValues{Name: "bad", Command: "bad", Env: "NO_EQUALS", Enabled: true})
	if a.int.View.Error.Peek() == "" {
		t.Fatal("malformed env accepted")
	}
	if list, _ := a.integrations.ListMCPServers(context.Background()); len(list) != 1 {
		t.Fatalf("bad server was stored: %+v", list)
	}
}
