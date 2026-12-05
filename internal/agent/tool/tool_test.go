package tool_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"poietica/internal/agent/tool"
)

func TestModelNames(t *testing.T) {
	cases := map[tool.ID]string{
		"builtin/fs/edit":               "edit",
		"builtin/fs/read":               "read",
		"plugin/acme.github/search":     "github__search",
		"plugin/acme.github/search_prs": "github__search_prs",
		"mcp/github/search_issues":      "mcp__github__search_issues",
		"mcp/my-server/list":            "mcp__my-server__list",
	}
	for id, want := range cases {
		if got := tool.ModelName(id); got != want {
			t.Errorf("ModelName(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestModelNameSanitizesAndCaps(t *testing.T) {
	long := tool.ID("mcp/a-very-long-server-name-that-goes-on-and-on/tool_name_with_more_words_here_and_more")
	name := tool.ModelName(long)
	if len(name) > tool.MaxModelName {
		t.Fatalf("name length %d: %q", len(name), name)
	}
	if tool.ModelName(long) != name {
		t.Fatal("long-name derivation is not deterministic")
	}
	if strings.ContainsAny(name, " ./:") {
		t.Fatalf("name contains invalid characters: %q", name)
	}
	// Underscores inside a segment collapse; the separators stay.
	if got := tool.ModelName("mcp/srv/weird__tool"); got != "mcp__srv__weird_tool" {
		t.Fatalf("collapsing = %q", got)
	}
}

type fakeTool struct {
	id    tool.ID
	model string
}

func (f fakeTool) Spec() tool.Spec {
	return tool.Spec{ID: f.id, Title: string(f.id), MaxEffects: tool.EffectRead}
}

func (f fakeTool) Plan(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
	return tool.Plan{}, nil
}

func (f fakeTool) Run(context.Context, tool.Env, tool.Call, tool.Plan) (tool.Result, error) {
	return tool.TextResult("ok"), nil
}

func TestResolveFiltersAndResolvesConflicts(t *testing.T) {
	r := tool.NewRegistry()
	_ = r.Add(fakeTool{id: "builtin/fs/read"})
	_ = r.Add(fakeTool{id: "mcp/github/read"})
	_ = r.Add(fakeTool{id: "plugin/acme.github/edit"})
	_ = r.Add(fakeTool{id: "mcp/github/edit"})

	set := tool.Resolve(r, nil, nil)
	if len(set.Entries) != 4 {
		t.Fatalf("entries = %d", len(set.Entries))
	}
	// builtin/edit does not exist, so plugin/edit and mcp/edit collide; both
	// get suffixes.
	models := map[string]int{}
	for _, e := range set.Entries {
		models[e.Model]++
	}
	if models["edit"] != 0 {
		t.Fatalf("conflicting name kept: %v", models)
	}
	if models["read"] != 1 || models["mcp__github__read"] != 1 {
		t.Fatalf("builtin read should keep its name: %v", models)
	}
	if models["github__edit"] != 1 {
		t.Fatalf("plugin edit name = %v", models)
	}

	// Deny wins over allow, and globs work on canonical IDs.
	set = tool.Resolve(r, []tool.ID{"mcp/*"}, []tool.ID{"mcp/github/read"})
	if len(set.Entries) != 1 || set.Entries[0].Canonical != "mcp/github/edit" {
		t.Fatalf("filtered set = %+v", set.Entries)
	}
}

func TestResolveDigestIsStable(t *testing.T) {
	r := tool.NewRegistry()
	_ = r.Add(fakeTool{id: "builtin/a/b"})
	_ = r.Add(fakeTool{id: "builtin/c/d"})
	a := tool.Resolve(r, nil, nil).Digest()
	b := tool.Resolve(r, nil, nil).Digest()
	if a != b || a == "" {
		t.Fatalf("digests = %q, %q", a, b)
	}
}

func TestRegistryRejectsDuplicates(t *testing.T) {
	r := tool.NewRegistry()
	_ = r.Add(fakeTool{id: "builtin/a/b"})
	if err := r.Add(fakeTool{id: "builtin/a/b"}); err == nil {
		t.Fatal("duplicate canonical ID accepted")
	}
}

func TestSchemaValidation(t *testing.T) {
	schema := json.RawMessage(`{
		"type":"object",
		"required":["path","mode"],
		"properties":{
			"path":{"type":"string","minLength":1},
			"mode":{"type":"string","enum":["read","write"]},
			"count":{"type":"integer","minimum":1},
			"tags":{"type":"array","items":{"type":"string"}}
		},
		"additionalProperties":false
	}`)
	cases := []struct {
		args string
		ok   bool
	}{
		{`{"path":"a.go","mode":"read"}`, true},
		{`{"path":"a.go","mode":"typo"}`, false},
		{`{"path":"","mode":"read"}`, false},
		{`{"mode":"read"}`, false},
		{`{"path":"a","mode":"read","count":1.5}`, false},
		{`{"path":"a","mode":"read","count":0}`, false},
		{`{"path":"a","mode":"read","tags":["x",2]}`, false},
		{`{"path":"a","mode":"read","extra":1}`, false},
	}
	for _, c := range cases {
		err := tool.ValidateSchema(schema, json.RawMessage(c.args))
		if c.ok && err != nil {
			t.Errorf("%s: unexpected error %v", c.args, err)
		}
		if !c.ok && err == nil {
			t.Errorf("%s: accepted", c.args)
		}
	}
}

func TestSchemaAlternatives(t *testing.T) {
	schema := json.RawMessage(`{"oneOf":[{"type":"string"},{"type":"integer"}]}`)
	if err := tool.ValidateSchema(schema, json.RawMessage(`"x"`)); err != nil {
		t.Fatalf("string: %v", err)
	}
	if err := tool.ValidateSchema(schema, json.RawMessage(`3`)); err != nil {
		t.Fatalf("integer: %v", err)
	}
	if err := tool.ValidateSchema(schema, json.RawMessage(`true`)); err == nil {
		t.Fatal("boolean accepted by oneOf")
	}
}
