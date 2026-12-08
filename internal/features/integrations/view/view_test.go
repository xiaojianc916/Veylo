package view_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/i18n"
	
	"veylo/internal/ui/uitest"

	"veylo/internal/features/integrations/view"
)

// TestMain pins the shipping language so the copy assertions stay meaningful.
func TestMain(m *testing.M) {
	_ = os.Setenv("MYGO_LOCALE", "zh-Hans")
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

func TestPluginsPage(t *testing.T) {
	m := view.NewModel()
	m.Plugins.Set([]view.Plugin{
		{ID: "workbuddy", Name: "WorkBuddy 反向代理", Version: "1.0.0", Description: "Official proxy",
			Official: true, Enabled: true, Loaded: true, Settings: "/settings/proxy"},
		{ID: "hello", Name: "Hello Panel", Version: "0.1.0", Description: "A runtime plugin",
			Enabled: true, Loaded: true, Permissions: []string{"tools"}, Tools: 1, Commands: 2, Panels: 1},
	})
	tt := uitest.New(t, m.PluginsPage, 1000, 900)
	for _, want := range []string{"插件", "官方内置", "运行时插件", "WorkBuddy 反向代理", "Hello Panel", "1 个工具 · 2 个命令 · 1 个面板"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("重载"); err != nil {
		t.Fatalf("Click reload: %v", err)
	}
	tt.Frame()
}

func TestPluginCallbacks(t *testing.T) {
	m := view.NewModel()
	m.Plugins.Set([]view.Plugin{{ID: "hello", Name: "Hello", Enabled: true, Loaded: true}})
	reloaded := ""
	enabled := false
	m.OnPluginReload = func(id string) { reloaded = id }
	m.OnPluginToggle = func(id string, on bool) { enabled = on }
	tt := uitest.New(t, m.PluginsPage, 900, 700)
	if err := tt.Click("重载"); err != nil {
		t.Fatalf("Click reload: %v", err)
	}
	tt.Frame()
	if reloaded != "hello" {
		t.Fatalf("reloaded = %q", reloaded)
	}
	if err := tt.Click("启用 Hello"); err != nil {
		t.Fatalf("Click toggle: %v", err)
	}
	tt.Frame()
	if enabled {
		t.Fatalf("toggle should turn the plugin off")
	}
}

func TestSkillsPage(t *testing.T) {
	m := view.NewModel()
	m.Skills.Set([]view.Skill{
		{Name: "review", Description: "Review a change", Path: "/u/review/SKILL.md", Source: "user",
			Enabled: true, Tools: []string{"read_file"}, Content: "Read the diff."},
		{Name: "deploy", Description: "Ship it", Path: "/w/.veylo/skills/deploy.md", Source: "workspace", Enabled: true},
	})
	tt := uitest.New(t, m.SkillsPage, 1000, 900)
	for _, want := range []string{"技能", "2 个技能", "review", "deploy", "用户", "工作区"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("查看"); err != nil {
		t.Fatalf("Click view: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Read the diff.") || !tt.HasText("/u/review/SKILL.md") {
		t.Fatalf("detail missing: %q", tt.Texts())
	}
}

func TestSkillsFilterAndToggle(t *testing.T) {
	m := view.NewModel()
	m.Skills.Set([]view.Skill{
		{Name: "review", Description: "Review", Path: "/a", Enabled: true},
		{Name: "deploy", Description: "Ship", Path: "/b", Enabled: true},
	})
	toggled := ""
	m.OnSkillToggle = func(path string, on bool) { toggled = path }
	tt := uitest.New(t, m.SkillsPage, 900, 800)
	if err := tt.Click("启用技能 deploy"); err != nil {
		t.Fatalf("Click toggle: %v", err)
	}
	tt.Frame()
	if toggled != "/b" {
		t.Fatalf("toggled = %q", toggled)
	}
	m.SkillQuery.Set("ship")
	tt.Frame()
	if tt.HasText("review") || !tt.HasText("deploy") {
		t.Fatalf("filter texts = %q", tt.Texts())
	}
}

func TestMCPPageAndForm(t *testing.T) {
	m := view.NewModel()
	m.Servers.Set([]view.MCPServer{
		{ID: "s1", Name: "github", Command: "npx", Args: []string{"-y", "server"}, Enabled: true,
			Consented: true, Connected: true, Tools: 3, Env: map[string]string{"TOKEN": "x"}},
		{ID: "s2", Name: "local", Command: "local-mcp", Enabled: false, Consented: true},
	})
	tt := uitest.New(t, m.MCPPage, 1000, 900)
	for _, want := range []string{"MCP", "github", "已连接 · 3 个工具", "local", "已停用", "环境变量 TOKEN"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	edited := ""
	m.OnMCPEdit = func(id string) { edited = id }
	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("Click edit: %v", err)
	}
	tt.Frame()
	if edited != "s1" {
		t.Fatalf("edited = %q", edited)
	}
}

func TestMCPFormSaves(t *testing.T) {
	m := view.NewModel()
	m.MCPFormOpen.Set(true)
	m.MCPForm.SetValues(view.MCPFormValues{
		ID: "s1", Name: "github", Command: "npx", Args: "-y\nserver", Env: "TOKEN=x", Enabled: true,
	})
	var saved view.MCPFormValues
	m.OnMCPSave = func(form view.MCPFormValues) { saved = form }
	tt := uitest.New(t, m.MCPPage, 1000, 1400)
	for _, want := range []string{"编辑 MCP 服务器", "名称", "命令", "参数", "环境变量", "保存"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("Click save: %v", err)
	}
	tt.Frame()
	if saved.ID != "s1" || saved.Name != "github" || saved.Command != "npx" || saved.Args != "-y\nserver" || saved.Env != "TOKEN=x" {
		t.Fatalf("saved = %+v", saved)
	}
}

func TestAgentsPage(t *testing.T) {
	m := view.NewModel()
	m.Agents.Set([]view.Agent{
		{Name: "Explore", Description: "Read-only investigation", Source: "built-in", ReadOnly: true,
			Tools: []string{"read_file"}, MaxSteps: 10, SystemPrompt: "You explore."},
		{Name: "tester", Description: "Runs tests", Source: "workspace", Model: "fast", Mode: "plan",
			Path: "/w/.veylo/agents/tester.md", Background: true, SystemPrompt: "You test."},
	})
	tt := uitest.New(t, m.AgentsPage, 1000, 900)
	for _, want := range []string{"子代理", "2 个子代理", "Explore", "tester", "内置", "只读", "后台", "模型 fast", "模式 plan"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("查看提示词"); err != nil {
		t.Fatalf("Click prompt: %v", err)
	}
	tt.Frame()
	if !tt.HasText("You explore.") {
		t.Fatalf("prompt missing: %q", tt.Texts())
	}
}

// TestPluginsFollowData loads the plugins after mount and expects the list to
// replace the empty state.
func TestPluginsFollowData(t *testing.T) {
	m := view.NewModel()
	m.Loading.Set(true)
	tt := uitest.New(t, m.PluginsPage, 1000, 800)
	if !tt.HasText("正在读取…") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.Loading.Set(false)
	m.Plugins.Set([]view.Plugin{{ID: "hello", Name: "Hello", Enabled: true, Loaded: true}})
	tt.Frame()
	if !tt.HasText("Hello") || tt.HasText("正在读取…") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestMCPFormFollowsEdit loads another server into the open editor.
func TestMCPFormFollowsEdit(t *testing.T) {
	m := view.NewModel()
	m.MCPFormOpen.Set(true)
	m.MCPForm.SetValues(view.MCPFormValues{Name: "first", Command: "one"})
	tt := uitest.New(t, m.MCPPage, 1000, 1400)
	if !tt.HasText("添加 MCP 服务器") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.MCPForm.SetValues(view.MCPFormValues{ID: "s2", Name: "second", Command: "two"})
	tt.Frame()
	if !tt.HasText("编辑 MCP 服务器") || tt.HasText("添加 MCP 服务器") {
		t.Fatalf("title did not follow: %q", tt.Texts())
	}
}
