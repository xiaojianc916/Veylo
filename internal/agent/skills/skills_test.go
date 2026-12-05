package skills

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poietica/internal/tools"
)

func TestParseFrontmatter(t *testing.T) {
	s := Parse("---\nname: review\ndescription: Review a diff\ntools: read_file, git_diff\n---\nDo the review.\n", "x.md", "workspace")
	if s.Name != "review" || s.Description != "Review a diff" || s.Content != "Do the review." {
		t.Fatalf("skill = %+v", s)
	}
	if len(s.Tools) != 2 || s.Tools[1] != "git_diff" {
		t.Fatalf("tools = %v", s.Tools)
	}
}

func TestLoadWorkspaceAndListing(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, ".zcode", "skills")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "review.md"), []byte("---\nname: review\ndescription: Review code\n---\nBody"), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry()
	n, err := reg.LoadWorkspace(dir)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if listing := reg.Listing(); !strings.Contains(listing, "review") {
		t.Fatalf("listing = %q", listing)
	}
	tool := Tool(reg)
	out, err := tool.Run(context.Background(), json.RawMessage(`{"name":"review"}`), tools.Env{})
	if err != nil || !strings.Contains(out, "Body") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := tool.Run(context.Background(), json.RawMessage(`{"name":"missing"}`), tools.Env{}); err == nil {
		t.Fatal("missing skill should error")
	}
}
