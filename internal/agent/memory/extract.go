package memory

import (
	"strings"
)

// Extract finds durable facts in a user message. It is deliberately
// conservative: only explicit preference/constraint language becomes a
// candidate, and the caller decides whether to write it.
func Extract(userText string) []Entry {
	var out []Entry
	seen := map[string]bool{}
	for _, raw := range strings.Split(userText, "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "-"))
		if line == "" || len([]rune(line)) > 300 {
			continue
		}
		lower := strings.ToLower(line)
		kind := ""
		switch {
		case hasAny(lower, "remember that", "remember:", "always ", "never ", "don't ever", "do not ever"):
			kind = "constraint"
		case hasAny(lower, "i prefer", "we prefer", "prefer to", "use ... instead", "instead of", "always use", "never use"):
			kind = "preference"
		case hasAny(lower, "we decided", "decision:", "let's go with", "we chose", "the plan is"):
			kind = "decision"
		}
		if kind == "" || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, Entry{Kind: kind, Text: line, Source: "turn"})
		if len(out) >= 5 {
			break
		}
	}
	return out
}

// Consolidate removes near-duplicate entries, keeping the newest wording.
func Consolidate(idx Index) Index {
	seen := map[string]bool{}
	var out []Entry
	for i := len(idx.Entries) - 1; i >= 0; i-- {
		e := idx.Entries[i]
		key := strings.ToLower(strings.Join(strings.Fields(e.Text), " "))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, e)
	}
	// Restore chronological order.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	idx.Entries = out
	return idx
}

func hasAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}
