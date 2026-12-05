package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"poietica/internal/domain"
	"poietica/internal/tools"
)

// SearchEntry is one indexed tool.
type SearchEntry struct {
	Name        string
	Description string
	Tool        tools.Tool
}

// SearchIndex exposes a subset of tools by name/description. ZCode uses this
// when the full tool set is too large to send every request (large MCP sets).
type SearchIndex struct {
	entries []SearchEntry
}

// NewSearchIndex builds an index from a tool list.
func NewSearchIndex(list []tools.Tool) *SearchIndex {
	idx := &SearchIndex{}
	for _, t := range list {
		idx.entries = append(idx.entries, SearchEntry{Name: t.Name, Description: t.Description, Tool: t})
	}
	return idx
}

// Search ranks tools by keyword overlap.
func (i *SearchIndex) Search(query string, limit int) []tools.Tool {
	if limit <= 0 {
		limit = 8
	}
	words := searchTokens(query)
	type scored struct {
		entry SearchEntry
		score int
	}
	var all []scored
	for _, e := range i.entries {
		name := strings.ToLower(e.Name)
		desc := strings.ToLower(e.Description)
		score := 0
		for _, w := range words {
			if strings.Contains(name, w) {
				score += 5
			}
			if strings.Contains(desc, w) {
				score += 2
			}
		}
		if len(words) == 0 {
			score = 1
		}
		if score > 0 {
			all = append(all, scored{entry: e, score: score})
		}
	}
	sort.SliceStable(all, func(a, b int) bool {
		if all[a].score == all[b].score {
			return all[a].entry.Name < all[b].entry.Name
		}
		return all[a].score > all[b].score
	})
	if len(all) > limit {
		all = all[:limit]
	}
	out := make([]tools.Tool, len(all))
	for n, s := range all {
		out[n] = s.entry.Tool
	}
	return out
}

// Tool returns the read-only tool_search tool. It returns JSON specs; it never
// executes the tools it finds.
func Tool(index *SearchIndex) tools.Tool {
	return tools.Tool{
		Name: "tool_search",
		Description: "Search the deferred tool catalog by name or description. " +
			"Use it when a capability is not in the current tool list; it returns schemas, not results.",
		Safety: domain.SafetyRead, ReadOnly: true, SideEffect: "none",
		Permission: "read", Risk: "low",
		Parameters: tools.ParamSchema(map[string]any{
			"query": tools.Prop("string", "What capability you need."),
			"limit": map[string]any{"type": "integer", "description": "Maximum matches (default 8)."},
		}, "query"),
		Run: func(_ context.Context, raw json.RawMessage, _ tools.Env) (string, error) {
			var in struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return "", err
			}
			found := index.Search(in.Query, in.Limit)
			type spec struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			}
			out := make([]spec, 0, len(found))
			for _, t := range found {
				out = append(out, spec{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
			}
			if len(out) == 0 {
				return "No matching tools.", nil
			}
			rawOut, _ := json.Marshal(out)
			return fmt.Sprintf("Matching tools (schemas only):\n%s", rawOut), nil
		},
	}
}

func searchTokens(s string) []string {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r < 0x4e00
	})
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		if len(f) < 2 || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}
