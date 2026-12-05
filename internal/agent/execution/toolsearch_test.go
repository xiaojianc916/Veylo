package execution

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"poietica/internal/domain"
	"poietica/internal/tools"
)

func TestSearchIndexRanksAndToolSearch(t *testing.T) {
	list := []tools.Tool{
		{Name: "read_file", Description: "Read a file from the workspace", ReadOnly: true, Permission: "read"},
		{Name: "write_file", Description: "Write a file", Permission: "edit"},
		{Name: "mcp__db__query", Description: "Run a SQL query", Permission: "plugin"},
	}
	idx := NewSearchIndex(list)
	got := idx.Search("read file", 2)
	if len(got) == 0 || got[0].Name != "read_file" {
		t.Fatalf("got = %+v", got)
	}
	tool := Tool(idx)
	out, err := tool.Run(context.Background(), json.RawMessage(`{"query":"sql"}`), tools.Env{})
	if err != nil || !strings.Contains(out, "mcp__db__query") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if tool.ReadOnly != true || tool.Safety != domain.SafetyRead {
		t.Fatalf("tool = %+v", tool)
	}
}
