package loop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"veylo/internal/agent/core"
)

func TestRestoredReadFilesReattachesDroppedReads(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha\nbeta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	display, _ := json.Marshal(map[string]any{
		"kind": "read", "path": "a.txt", "partial": false,
	})
	history := []core.Message{
		{Role: core.RoleAssistant, Parts: []core.Part{{
			Kind: core.PartToolResult,
			Result: &core.ToolResult{
				CallID: "c1", Display: display,
			},
		}}},
		{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "recent"}}},
	}
	got := restoredReadFiles(history[:1], root)
	if !strings.Contains(got, "# Restored files after compaction") ||
		!strings.Contains(got, "a.txt") || !strings.Contains(got, "alpha") || !strings.Contains(got, "beta") {
		t.Fatalf("restore = %q", got)
	}
	// A partial read is not restored: its content was never complete.
	display, _ = json.Marshal(map[string]any{"kind": "read", "path": "a.txt", "partial": true})
	history[0].Parts[0].Result.Display = display
	if got := restoredReadFiles(history[:1], root); got != "" {
		t.Fatalf("partial read restored: %q", got)
	}
}
