package integrations_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadSkillOnlyEnabled(t *testing.T) {
	m, userDir := setup(t)
	skillPath := filepath.Join(userDir, "skills", "deploy", "SKILL.md")
	writeFile(t, skillPath, "---\nname: deploy\ndescription: ship it\n---\nRun make deploy.\n")

	body, ok := m.LoadSkill("", "deploy")
	if !ok || !strings.Contains(body, "make deploy") {
		t.Fatalf("LoadSkill = %q, %v", body, ok)
	}
	if _, ok := m.LoadSkill("", "Deploy"); !ok {
		t.Fatal("skill names should match case-insensitively")
	}
	if err := m.SetSkillEnabled(context.Background(), skillPath, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.LoadSkill("", "deploy"); ok {
		t.Fatal("disabled skill was loaded")
	}
	if _, ok := m.LoadSkill("", "missing"); ok {
		t.Fatal("unknown skill was loaded")
	}
}

func TestStaticIncludesInstructionsAndMemory(t *testing.T) {
	m, userDir := setup(t)
	workspace := t.TempDir()
	writeFile(t, filepath.Join(workspace, "AGENTS.md"), "Root rule: run tests.")
	writeFile(t, filepath.Join(workspace, ".poietica", "AGENTS.md"), "Poietica rule: keep the diff small.")
	writeFile(t, filepath.Join(workspace, ".poietica", "memory", "MEMORY.md"), "- setup: use bun\n")
	writeFile(t, filepath.Join(userDir, "memory", "MEMORY.md"), "- style: no emojis\n")

	blocks := m.Static(workspace)
	joined := strings.Join(blocks, "\n---\n")
	for _, want := range []string{
		"Root rule: run tests.",
		"Poietica rule: keep the diff small.",
		"- setup: use bun",
		"- style: no emojis",
		"User memory index",
		"Project memory index",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in blocks:\n%s", want, joined)
		}
	}
}

func TestStaticWithoutWorkspaceOnlyUserMemory(t *testing.T) {
	m, userDir := setup(t)
	writeFile(t, filepath.Join(userDir, "memory", "MEMORY.md"), "- style: short replies\n")
	blocks := m.Static("")
	joined := strings.Join(blocks, "\n")
	if !strings.Contains(joined, "short replies") {
		t.Fatalf("blocks = %q", joined)
	}
	if strings.Contains(joined, "Project memory index") {
		t.Fatalf("project block without workspace: %q", joined)
	}
}

func TestStaticTruncatesLargeInstructionFile(t *testing.T) {
	m, _ := setup(t)
	workspace := t.TempDir()
	writeFile(t, filepath.Join(workspace, "AGENTS.md"), strings.Repeat("x", 40<<10))
	blocks := m.Static(workspace)
	if len(blocks) == 0 || !strings.Contains(blocks[0], "[truncated]") {
		t.Fatalf("blocks = %q", strings.Join(blocks, "\n"))
	}
}
