package memory

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreAppendAndPromptBlock(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "memory"))
	ws := t.TempDir()
	if _, err := store.Append(ws, Entry{Kind: "preference", Text: "Use tabs in Go files."}); err != nil {
		t.Fatal(err)
	}
	idx, err := store.Load(ws)
	if err != nil || len(idx.Entries) != 1 {
		t.Fatalf("idx=%+v err=%v", idx, err)
	}
	block := store.PromptBlock(ws)
	if !strings.Contains(block, "Use tabs") || !strings.Contains(block, "preference") {
		t.Fatalf("block = %q", block)
	}
	// Duplicate text is ignored.
	if _, err := store.Append(ws, Entry{Kind: "preference", Text: "Use tabs in Go files."}); err != nil {
		t.Fatal(err)
	}
	idx, _ = store.Load(ws)
	if len(idx.Entries) != 1 {
		t.Fatalf("duplicate stored: %+v", idx.Entries)
	}
}

func TestExtractAndRecall(t *testing.T) {
	entries := Extract("Please remember that the API uses snake_case.\nI prefer small commits.\nThis line is noise.")
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	idx := Index{Entries: []Entry{
		{Kind: "fact", Text: "The API uses snake_case."},
		{Kind: "preference", Text: "Small commits are preferred."},
		{Kind: "fact", Text: "Unrelated."},
	}}
	got := Recall(idx, "how should API casing work?", 2)
	if len(got) != 1 || !strings.Contains(got[0].Text, "snake_case") {
		t.Fatalf("recall = %+v", got)
	}
}

func TestConsolidate(t *testing.T) {
	idx := Index{Entries: []Entry{
		{Text: "Use tabs"},
		{Text: "use tabs"},
		{Text: "Other"},
	}}
	got := Consolidate(idx)
	if len(got.Entries) != 2 {
		t.Fatalf("entries = %+v", got.Entries)
	}
}
