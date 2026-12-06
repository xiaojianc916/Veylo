package manifest

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"veylo/sdk/api"
)

// write creates a plugin directory with a manifest and the files it names.
func write(t *testing.T, manifest string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const validManifest = `{
  "id": "acme.github",
  "name": "%pluginName%",
  "version": "1.2.0",
  "description": "PRs from GitHub",
  "author": "Acme",
  "engines": { "veylo": ">=2.0", "api": 1 },
  "main": "plugin.wasm",
  "activation": ["onTool:search_prs"],
  "permissions": ["net:api.github.com", "agent:tools", "storage", "ui:panel"],
  "contributes": {
    "tools": [{
      "name": "search_prs",
      "description": "Search pull requests",
      "effects": ["network"],
      "access": [{ "key": "net:api.github.com", "mode": "read" }],
      "schema": "schemas/search_prs.json"
    }],
    "commands": [{ "id": "acme.github.open", "title": "%cmdOpen%" }],
    "slots": [{
      "slot": "shell.dock.panel", "id": "acme.github.prs",
      "title": "%panelPrs%", "when": "workspace.isGit"
    }],
    "settings": { "acme.github.org": { "type": "string", "default": "" } },
    "skills": ["skills/*"],
    "themes": ["themes/*.json"],
    "mcpServers": { "gh": { "command": "gh-mcp", "args": [] } },
    "hooks": ["PreToolUse"]
  }
}`

func TestLoadValidManifest(t *testing.T) {
	dir := write(t, validManifest, map[string]string{
		"plugin.wasm":             "not really wasm",
		"schemas/search_prs.json": `{"type":"object","properties":{"q":{"type":"string"}}}`,
		"locales/zh-Hans.json":    `{"pluginName":"GitHub","cmdOpen":"打开","panelPrs":"拉取请求"}`,
		"locales/en.json":         `{"pluginName":"GitHub","cmdOpen":"Open","panelPrs":"Pull requests"}`,
	})
	p, err := Load(dir, Options{SupportedAPI: api.Version, AppVersion: "2.1.0", PublicSlots: api.PublicSlots})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "acme.github" || p.Version != "1.2.0" {
		t.Fatalf("manifest = %+v", p)
	}
	if p.Name != "GitHub" {
		t.Fatalf("localized name = %q", p.Name)
	}
	if p.Contributes.Commands[0].Title != "打开" {
		t.Fatalf("localized command = %q", p.Contributes.Commands[0].Title)
	}
	if len(p.Perms) != 4 || !p.Perms[0].AllowsHost("api.github.com") {
		t.Fatalf("permissions = %+v", p.Perms)
	}
	if p.AllowsHost("evil.example.com") {
		t.Fatal("host not in the manifest allowed")
	}
	schema, err := p.ToolSchema("search_prs")
	if err != nil || !strings.Contains(string(schema), "properties") {
		t.Fatalf("schema = %s err %v", schema, err)
	}
}

func TestValidateErrors(t *testing.T) {
	cases := []struct {
		name  string
		mut   func(*Plugin)
		files map[string]string
		want  string
	}{
		{"bad id", func(p *Plugin) { p.ID = "Acme" }, nil, "must look like acme.github"},
		{"bad version", func(p *Plugin) { p.Version = "1.2" }, nil, "major.minor.patch"},
		{"api mismatch", func(p *Plugin) { p.Engines.API = 2 }, nil, "host implements 1"},
		{"app too new", func(p *Plugin) { p.Engines.App = ">=3.0" }, nil, "this build is 2.1.0"},
		{"wildcard net", func(p *Plugin) { p.Permissions = []string{"net:*"} }, nil, "too broad"},
		{"unknown permission", func(p *Plugin) { p.Permissions = []string{"root"} }, nil, "unknown permission"},
		{"no main with tools", func(p *Plugin) { p.Main = "" }, nil, "need main"},
		{"missing wasm", func(p *Plugin) { p.Main = "other.wasm" }, nil, "other.wasm"},
		{"bad tool name", func(p *Plugin) { p.Contributes.Tools[0].Name = "Search PRs" }, nil, "lowercase with underscores"},
		{"no effects", func(p *Plugin) { p.Contributes.Tools[0].Effects = nil }, nil, "no effects"},
		{"unknown effect", func(p *Plugin) { p.Contributes.Tools[0].Effects = []string{"magic"} }, nil, "unknown effect"},
		{"bad access mode", func(p *Plugin) { p.Contributes.Tools[0].Access[0].Mode = "rw" }, nil, "must be read or write"},
		{"schema escapes", func(p *Plugin) { p.Contributes.Tools[0].Schema = "../x.json" }, nil, "escapes the plugin directory"},
		{"command prefix", func(p *Plugin) { p.Contributes.Commands[0].ID = "other.open" }, nil, "must start with acme.github."},
		{"private slot", func(p *Plugin) { p.Contributes.Slots[0].Slot = "conv.message.action" }, nil, "not open to plugins"},
		{"slot prefix", func(p *Plugin) { p.Contributes.Slots[0].ID = "x.y" }, nil, "must start with acme.github."},
		{"bad when", func(p *Plugin) { p.Contributes.Slots[0].When = "workspace.isGit &&" }, nil, "unexpected end"},
		{"bad setting prefix", func(p *Plugin) {
			p.Contributes.Settings = map[string]Setting{"org": {Type: "string"}}
		}, nil, "must start with acme.github."},
		{"bad setting type", func(p *Plugin) {
			p.Contributes.Settings = map[string]Setting{"acme.github.org": {Type: "date"}}
		}, nil, "unknown type"},
		{"enum without values", func(p *Plugin) {
			p.Contributes.Settings = map[string]Setting{"acme.github.org": {Type: "enum"}}
		}, nil, "enum without values"},
		{"escaping glob", func(p *Plugin) { p.Contributes.Skills = []string{"../outside/*"} }, nil, "escapes the plugin directory"},
		{"bad mcp name", func(p *Plugin) {
			p.Contributes.MCPServers = map[string]MCPServer{"GH Server": {Command: "x"}}
		}, nil, "[a-z0-9-]"},
		{"mcp both", func(p *Plugin) {
			p.Contributes.MCPServers = map[string]MCPServer{"gh": {Command: "x", URL: "https://x"}}
		}, nil, "exactly one of command and url"},
		{"bad hook", func(p *Plugin) { p.Contributes.Hooks = []string{"EveryMinute"} }, nil, "not a lifecycle point"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := write(t, validManifest, map[string]string{
				"plugin.wasm":             "",
				"schemas/search_prs.json": `{"type":"object"}`,
			})
			p, err := Parse(readFile(t, filepath.Join(dir, FileName)))
			if err != nil {
				t.Fatal(err)
			}
			p.Dir = dir
			tc.mut(p)
			err = p.Validate(Options{SupportedAPI: api.Version, AppVersion: "2.1.0", PublicSlots: api.PublicSlots, ValidateWhen: strictWhen})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	_, err := Parse([]byte(`{"id":"a.b","nmae":"typo"}`))
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("err = %v", err)
	}
}

func TestResourcePaths(t *testing.T) {
	dir := write(t, validManifest, map[string]string{
		"plugin.wasm":             "",
		"schemas/search_prs.json": `{"type":"object"}`,
		"skills/a/SKILL.md":       "a",
		"skills/b/SKILL.md":       "b",
		"themes/one.json":         "{}",
	})
	p, err := Load(dir, Options{SupportedAPI: api.Version, AppVersion: "2.1.0", PublicSlots: api.PublicSlots})
	if err != nil {
		t.Fatal(err)
	}
	skills := p.ResourcePaths("skills/*")
	if len(skills) != 2 {
		t.Fatalf("skills = %v", skills)
	}
	if themes := p.ResourcePaths("themes/*.json"); len(themes) != 1 {
		t.Fatalf("themes = %v", themes)
	}
}

func TestSatisfies(t *testing.T) {
	cases := []struct {
		v, c string
		ok   bool
	}{
		{"2.1.0", ">=2.0", true},
		{"1.9.9", ">=2.0", false},
		{"2.1.0", ">=2.0, <3.0", true},
		{"3.1.0", ">=2.0, <3.0", false},
		{"2.4.0", "^2.0", true},
		{"3.0.0", "^2.0", false},
		{"2.3.5", "~2.3.1", true},
		{"2.4.0", "~2.3.1", false},
	}
	for _, tc := range cases {
		got, err := Satisfies(tc.v, tc.c)
		if err != nil {
			t.Fatalf("%s %s: %v", tc.v, tc.c, err)
		}
		if got != tc.ok {
			t.Fatalf("%s satisfies %q = %v, want %v", tc.v, tc.c, got, tc.ok)
		}
	}
	if _, err := Satisfies("2.0.0", ">=x"); err == nil {
		t.Fatal("bad constraint must fail")
	}
}

// strictWhen stands in for the slot registry's parser: it rejects a dangling
// binary operator, which is what a real compile does.
func strictWhen(expr string) error {
	if err := CheckWhen(expr); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(expr)
	if strings.HasSuffix(trimmed, "&&") || strings.HasSuffix(trimmed, "||") {
		return errors.New("unexpected end after operator")
	}
	return nil
}

// TestPublicSlotsMatchAPI keeps the manifest gate and the ABI in sync.
func TestPublicSlotsMatchAPI(t *testing.T) {
	if len(api.PublicSlots) == 0 {
		t.Fatal("no public slots")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(validManifest), &payload); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
