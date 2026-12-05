package context

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuilderLayersSectionsAndCacheHints(t *testing.T) {
	cfg := Config{
		Workspace:     "C:/work/project",
		Model:         "test-model",
		ApprovalMode:  "build",
		ThreadMode:    "goal",
		Goal:          "ship it",
		Date:          time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		Instructions:  UserInstructions{Path: "AGENTS.md", Content: "Use tabs."},
		Skills:        "skill: review",
		Memory:        "memory: prefers Go",
		ExtraSystem:   "Be extra careful.",
		ContextWindow: 100000,
	}
	res := New(cfg).Build()
	if !strings.Contains(res.System, "Poietica") || !strings.Contains(res.System, "poietica-agent") {
		t.Fatalf("system = %q", res.System)
	}
	if !strings.Contains(res.System, "Use tabs.") {
		t.Fatalf("instructions missing: %q", res.System)
	}
	if !strings.Contains(res.System, "GOAL mode") || !strings.Contains(res.System, "ship it") {
		t.Fatalf("goal missing: %q", res.System)
	}
	if !strings.Contains(res.MetaUser, "skill: review") || !strings.Contains(res.MetaUser, "memory: prefers Go") {
		t.Fatalf("meta = %q", res.MetaUser)
	}
	if len(res.Messages) != 2 || res.Messages[0].Role != "system" || res.Messages[1].Role != "user" {
		t.Fatalf("messages = %+v", res.Messages)
	}
	if res.TotalTokens <= 0 {
		t.Fatalf("tokens = %d", res.TotalTokens)
	}
	var stable, dynamic int
	for _, s := range res.Sections {
		if s.CacheHint == CacheStable {
			stable++
		} else {
			dynamic++
		}
	}
	if stable == 0 || dynamic == 0 {
		t.Fatalf("cache hints: stable=%d dynamic=%d", stable, dynamic)
	}
}

func TestResolveInstructionsFindsNearestFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("root rules"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got := ResolveInstructions(sub, 0)
	if !strings.Contains(got.Content, "root rules") || got.Path == "" {
		t.Fatalf("instructions = %+v", got)
	}
}

func TestEstimateTokens(t *testing.T) {
	if EstimateTokens("") != 0 {
		t.Fatal("empty should be zero")
	}
	if EstimateTokens("abc") != 1 {
		t.Fatalf("got %d", EstimateTokens("abc"))
	}
	if EstimateTokens(strings.Repeat("x", 10)) != 4 {
		t.Fatalf("got %d", EstimateTokens(strings.Repeat("x", 10)))
	}
}
