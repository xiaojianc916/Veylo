package integrations_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poietica/internal/base/db"
	"poietica/internal/features/integrations"
)

type pluginSource struct {
	plugins  []integrations.Plugin
	dir      string
	enabled  map[string]bool
	reloaded []string
	all      int
}

func (p *pluginSource) List() []integrations.Plugin { return p.plugins }
func (p *pluginSource) Dir() string                 { return p.dir }
func (p *pluginSource) SetEnabled(id string, enabled bool) error {
	p.enabled[id] = enabled
	return nil
}
func (p *pluginSource) Reload(id string) error {
	p.reloaded = append(p.reloaded, id)
	return nil
}
func (p *pluginSource) ReloadAll() { p.all++ }

type legacyMCP struct{ servers []integrations.MCPServer }

func (l legacyMCP) LegacyMCPServers() []integrations.MCPServer { return l.servers }

type statusSource struct {
	status map[string]integrations.MCPStatus
}

func (s statusSource) Status() map[string]integrations.MCPStatus { return s.status }

func setup(t *testing.T) (*integrations.Module, string) {
	t.Helper()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(t.TempDir(), "i.db"), Migrations: integrations.Migrations(),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	userDir := t.TempDir()
	m := integrations.New(integrations.Deps{DB: h.DB, UserDir: userDir})
	if err := m.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return m, userDir
}

func TestMCPCRUDAndNotifications(t *testing.T) {
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(t.TempDir(), "m.db"), Migrations: integrations.Migrations(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	var changes [][]integrations.MCPServer
	m := integrations.New(integrations.Deps{
		DB: h.DB, UserDir: t.TempDir(),
		MCPStatus:        statusSource{status: map[string]integrations.MCPStatus{"gh": {Connected: true, Tools: 2}}},
		OnServersChanged: func(list []integrations.MCPServer) { changes = append(changes, list) },
	})
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	server, err := m.SaveMCPServer(ctx, integrations.MCPServer{
		Name: "gh", Command: "gh-mcp", Args: []string{"serve"}, Env: map[string]string{"TOKEN": "x"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if server.ID == "" || len(changes) != 1 {
		t.Fatalf("server = %+v, changes = %d", server, len(changes))
	}
	list, err := m.ListMCPServers(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "gh" || len(list[0].Args) != 1 || list[0].Env["TOKEN"] != "x" {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if status := m.MCPStatuses()["gh"]; !status.Connected || status.Tools != 2 {
		t.Fatalf("status = %+v", status)
	}
	// Duplicate names are rejected by the unique index.
	if _, err := m.SaveMCPServer(ctx, integrations.MCPServer{Name: "gh", Command: "other", Enabled: true}); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if err := m.SetMCPEnabled(ctx, server.ID, false); err != nil {
		t.Fatalf("SetMCPEnabled: %v", err)
	}
	got, _ := m.GetMCPServer(ctx, server.ID)
	if got.Enabled {
		t.Fatalf("server still enabled: %+v", got)
	}
	if err := m.DeleteMCPServer(ctx, server.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if list, _ := m.ListMCPServers(ctx); len(list) != 0 {
		t.Fatalf("list after delete = %+v", list)
	}
	if len(changes) != 3 {
		t.Fatalf("notifications = %d, want 3", len(changes))
	}
}

func TestMCPValidation(t *testing.T) {
	m, _ := setup(t)
	ctx := context.Background()
	cases := []integrations.MCPServer{
		{Name: "", Command: "x"},
		{Name: "UPPER", Command: "x"},
		{Name: "has space", Command: "x"},
		{Name: strings.Repeat("a", 25), Command: "x"},
		{Name: "ok", Command: "  "},
		{Name: "ok", Command: "x", Env: map[string]string{"A B": "x"}},
	}
	for i, server := range cases {
		if _, err := m.SaveMCPServer(ctx, server); err == nil {
			t.Errorf("case %d accepted: %+v", i, server)
		}
	}
}

func TestLegacyMCPImport(t *testing.T) {
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(t.TempDir(), "l.db"), Migrations: integrations.Migrations(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	m := integrations.New(integrations.Deps{
		DB: h.DB, UserDir: t.TempDir(),
		LegacyMCP: legacyMCP{servers: []integrations.MCPServer{
			{Name: "old", Command: "old-mcp", Enabled: true},
			{Name: "bad name", Command: "x"},
		}},
	})
	if err := m.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	list, err := m.ListMCPServers(context.Background())
	if err != nil || len(list) != 1 || list[0].Name != "old" || list[0].ID == "" {
		t.Fatalf("imported = %+v, %v", list, err)
	}
}

func TestSkillsDiscoveryAndToggle(t *testing.T) {
	m, userDir := setup(t)
	workspace := t.TempDir()
	// A user-level folder skill.
	userSkill := filepath.Join(userDir, "skills", "review")
	if err := os.MkdirAll(userSkill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userSkill, "SKILL.md"), []byte(`---
name: review
description: Review a change
tools: read_file, grep
---
Read the diff carefully.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	// A workspace skill with the same name overrides the user one.
	wsDir := filepath.Join(workspace, ".poietica", "skills")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "review.md"), []byte(`---
name: review
description: Workspace review
---
Workspace body.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "deploy.md"), []byte("# deploy\nShip it.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skills, err := m.ListSkills(context.Background(), workspace)
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	if len(skills) != 2 {
		t.Fatalf("skills = %+v", skills)
	}
	byName := map[string]integrations.Skill{}
	for _, skill := range skills {
		byName[skill.Name] = skill
	}
	if byName["review"].Description != "Workspace review" || byName["review"].Content != "Workspace body." {
		t.Fatalf("workspace did not override: %+v", byName["review"])
	}
	if !byName["deploy"].Enabled || byName["deploy"].Content != "# deploy\nShip it." {
		t.Fatalf("deploy = %+v", byName["deploy"])
	}
	listing := m.Listing(workspace)
	if !strings.Contains(listing, "review: Workspace review") || !strings.Contains(listing, "deploy:") {
		t.Fatalf("listing = %q", listing)
	}
	if err := m.SetSkillEnabled(context.Background(), byName["deploy"].Path, false); err != nil {
		t.Fatalf("SetSkillEnabled: %v", err)
	}
	skills, _ = m.ListSkills(context.Background(), workspace)
	for _, skill := range skills {
		if skill.Name == "deploy" && skill.Enabled {
			t.Fatal("deploy still enabled")
		}
	}
	if listing := m.Listing(workspace); strings.Contains(listing, "deploy:") {
		t.Fatalf("disabled skill listed: %q", listing)
	}
}

func TestAgentsDiscovery(t *testing.T) {
	m, userDir := setup(t)
	workspace := t.TempDir()
	agentsDir := filepath.Join(userDir, "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentsDir, "tester.md"), []byte(`---
name: tester
description: Runs tests
model: fast
mode: plan
tools: [read_file, run_command]
max_steps: 12
read_only: true
---
You test things.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	// The workspace definition overrides the user definition by name.
	wsAgents := filepath.Join(workspace, ".poietica", "agents")
	if err := os.MkdirAll(wsAgents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsAgents, "tester.md"), []byte(`---
name: tester
description: Workspace tests
---
Workspace prompt.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	agents := m.ListAgents(workspace)
	byName := map[string]integrations.AgentDefinition{}
	for _, agent := range agents {
		byName[agent.Name] = agent
	}
	if _, ok := byName["Explore"]; !ok {
		t.Fatalf("built-in Explore missing: %+v", agents)
	}
	tester, ok := byName["tester"]
	if !ok || tester.Description != "Workspace tests" || tester.SystemPrompt != "Workspace prompt." {
		t.Fatalf("tester = %+v", tester)
	}
	// Without a workspace override the user file is used.
	userAgents := m.ListAgents("")
	for _, agent := range userAgents {
		if agent.Name == "tester" {
			if agent.Model != "fast" || agent.Mode != "plan" || agent.MaxSteps != 12 ||
				!agent.ReadOnly || len(agent.Tools) != 2 {
				t.Fatalf("user tester = %+v", agent)
			}
		}
	}
	if _, ok := m.Agent(workspace, "tester"); !ok {
		t.Fatal("Agent lookup failed")
	}
}

func TestPluginDelegation(t *testing.T) {
	source := &pluginSource{
		dir: "/plugins", enabled: map[string]bool{},
		plugins: []integrations.Plugin{
			{ID: "official", Name: "Official", Official: true, Enabled: true, Settings: "/settings/proxy"},
			{ID: "hello", Name: "Hello", Enabled: true, Loaded: true},
		},
	}
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(t.TempDir(), "p.db"), Migrations: integrations.Migrations(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	m := integrations.New(integrations.Deps{DB: h.DB, Plugins: source})
	if list := m.Plugins(); len(list) != 2 || !list[0].Official {
		t.Fatalf("Plugins = %+v", list)
	}
	if m.PluginsDir() != "/plugins" {
		t.Fatalf("dir = %q", m.PluginsDir())
	}
	if err := m.SetPluginEnabled("hello", false); err != nil || source.enabled["hello"] {
		t.Fatalf("SetPluginEnabled = %v, %+v", err, source.enabled)
	}
	if err := m.ReloadPlugin("hello"); err != nil || len(source.reloaded) != 1 {
		t.Fatalf("ReloadPlugin = %v, %+v", err, source.reloaded)
	}
	m.ReloadAllPlugins()
	if source.all != 1 {
		t.Fatalf("ReloadAll = %d", source.all)
	}
}
