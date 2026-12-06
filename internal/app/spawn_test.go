package app

import (
	"strings"
	"testing"

	"poietica/internal/agent/core"
	"poietica/internal/agent/tool"
	"poietica/internal/agent/tools"
	"poietica/internal/features/integrations"
)

func builtinRegistry(t *testing.T) *tool.Registry {
	t.Helper()
	reg := tool.NewRegistry()
	if err := tools.Register(reg); err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestToolIDsMapsModelNamesAndCanonicalIDs(t *testing.T) {
	reg := builtinRegistry(t)
	ids := toolIDs(reg, []string{"read", "builtin/fs/edit", "stale-name"})
	if len(ids) != 2 || ids[0] != "builtin/fs/read" || ids[1] != "builtin/fs/edit" {
		t.Fatalf("ids = %v", ids)
	}
	if got := toolIDs(reg, nil); got != nil {
		t.Fatalf("empty names = %v", got)
	}
	if got := toolIDs(reg, []string{"stale-name"}); len(got) != 1 || got[0] != "builtin/none/none" {
		t.Fatalf("unresolved names = %v", got)
	}
}

func TestLastAssistantTextSkipsToolOnlyMessages(t *testing.T) {
	messages := []core.Message{
		{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "do it"}}},
		{Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartToolCall}}},
	}
	if got := lastAssistantText(messages); got != "" {
		t.Fatalf("text = %q", got)
	}
	messages = append(messages, core.Message{
		Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartText, Text: "done"}},
	})
	if got := lastAssistantText(messages); got != "done" {
		t.Fatalf("text = %q", got)
	}
}

func TestSubagentSystemAddsIsolationRules(t *testing.T) {
	system := subagentSystem(integrations.AgentDefinition{
		Description: "Read-only research", SystemPrompt: "Investigate.",
	})
	for _, want := range []string{"Investigate.", "Read-only research", "cannot spawn"} {
		if !strings.Contains(system, want) {
			t.Errorf("system missing %q: %s", want, system)
		}
	}
}
