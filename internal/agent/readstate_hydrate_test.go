package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

func TestHydrateReadStatesFromDisplay(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	display, _ := json.Marshal(map[string]any{
		"kind": "read", "path": "a.txt", "hash": tool.HashBytes([]byte("one\n")),
		"size": info.Size(), "mtimeMs": info.ModTime().UnixMilli(),
		"offset": 1, "limit": 2000, "partial": false,
	})
	state := tool.NewReadState()
	messages := []core.Message{{Parts: []core.Part{{
		Kind: core.PartToolResult,
		Result: &core.ToolResult{
			CallID: "c1", Display: display,
		},
	}}}}
	hydrateReadStates(state, messages, root)
	entry, ok := state.Entry(path)
	if !ok || entry.Hash != tool.HashBytes([]byte("one\n")) || entry.Partial {
		t.Fatalf("entry = %+v ok=%t", entry, ok)
	}
	if state.WasModified(path) {
		t.Fatal("fresh file reported modified")
	}
	if err := os.WriteFile(path, []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !state.WasModified(path) {
		t.Fatal("changed file not reported modified")
	}
}
