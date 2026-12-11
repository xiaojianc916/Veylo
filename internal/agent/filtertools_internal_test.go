package agent

import (
	"testing"

	"veylo/internal/agent/llm"
	"veylo/internal/agent/tool"
)

func namedTool(id string) tool.Tool {
	return tool.Func{S: tool.Spec{ID: tool.ID(id), Title: id}}
}

func TestFilterToolsTiersTheSurface(t *testing.T) {
	reg := tool.NewRegistry()
	for _, id := range []string{
		"builtin/fs/read", "builtin/web/fetch", "builtin/prompt/skill",
		"mcp/srv/search", "plugin/x/y",
	} {
		if err := reg.Add(namedTool(id)); err != nil {
			t.Fatal(err)
		}
	}
	rt := NewRuntime(Config{Model: llm.ModelInfo{ID: "m"}}, Deps{})
	set := rt.filterTools(tool.Resolve(reg, nil, nil))
	deferred := map[tool.ID]bool{}
	for _, entry := range set.Entries {
		deferred[entry.Canonical] = entry.Deferred
	}
	if deferred["builtin/fs/read"] {
		t.Fatal("the core read tool was deferred")
	}
	for _, id := range []tool.ID{"builtin/web/fetch", "builtin/prompt/skill", "mcp/srv/search", "plugin/x/y"} {
		if !deferred[id] {
			t.Fatalf("%s was not deferred: %+v", id, deferred)
		}
	}

	// "full" keeps every schema active for a small registry.
	full := NewRuntime(Config{Model: llm.ModelInfo{ID: "m"}, ToolSurface: "full"}, Deps{})
	for _, entry := range full.filterTools(tool.Resolve(reg, nil, nil)).Entries {
		if entry.Deferred {
			t.Fatalf("%s was deferred under the full surface", entry.Canonical)
		}
	}
}
