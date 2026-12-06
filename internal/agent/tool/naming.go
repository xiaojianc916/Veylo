package tool

import (
	"crypto/sha256"
	"encoding/base32"
	"sort"
	"strings"
)

// MaxModelName is the longest tool name sent to a model. It is the intersection
// of the mainstream providers' limits.
const MaxModelName = 64

// ModelName derives the model-facing name from a canonical ID.
//
//	builtin/fs/edit            → edit
//	plugin/acme.github/search  → github__search
//	mcp/github/search_issues   → mcp__github__search_issues
//
// The result uses only [A-Za-z0-9_-], collapses double underscores inside a
// segment, and is capped at 64 characters with a deterministic hash suffix.
func ModelName(id ID) string {
	parts := strings.Split(string(id), "/")
	var base string
	switch {
	case len(parts) >= 3 && parts[0] == "builtin":
		base = segment(parts[len(parts)-1])
	case len(parts) >= 3 && parts[0] == "plugin":
		base = segment(slug(parts[1])) + "__" + segment(parts[len(parts)-1])
	case len(parts) >= 3 && parts[0] == "mcp":
		base = "mcp__" + segment(parts[1]) + "__" + segment(parts[len(parts)-1])
	case len(parts) >= 1:
		base = segment(parts[len(parts)-1])
	}
	if base == "" {
		base = "tool"
	}
	return capName(base, id)
}

func capName(base string, id ID) string {
	if len(base) <= MaxModelName {
		return base
	}
	suffix := "_" + hashSuffix(id, 6)
	keep := MaxModelName - len(suffix)
	return base[:keep] + suffix
}

func hashSuffix(s ID, n int) string {
	sum := sha256.Sum256([]byte(s))
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:])
	return strings.ToLower(enc[:n])
}

// segment makes one segment safe for a model name: allowed characters only,
// and no "__" inside, because that is the separator.
func segment(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	for strings.Contains(out, "__") {
		out = strings.ReplaceAll(out, "__", "_")
	}
	out = strings.Trim(out, "_")
	return out
}

func slug(pluginID string) string {
	if i := strings.LastIndex(pluginID, "."); i >= 0 {
		return pluginID[i+1:]
	}
	return pluginID
}

// reservedPluginSlug reports whether a plugin may use slug as its short name.
// "mcp" would collide with the MCP prefix and a builtin name would shadow a
// builtin tool.
func reservedPluginSlug(slug string, builtinNames map[string]bool) bool {
	return slug == "mcp" || builtinNames[slug]
}

// matchGlob matches a whole canonical ID against a pattern where * is any run
// of characters.
func matchGlob(pattern, value string) bool {
	if pattern == "" || pattern == "*" {
		return true
	}
	// Dynamic programming keeps the matcher simple and avoids regexp escapes
	// for IDs that contain dots, slashes and stars.
	prev := make([]bool, len(value)+1)
	prev[0] = true
	for i := 0; i < len(pattern); i++ {
		cur := make([]bool, len(value)+1)
		if pattern[i] == '*' {
			cur[0] = prev[0]
			for j := 1; j <= len(value); j++ {
				cur[j] = prev[j] || cur[j-1]
			}
		} else {
			for j := 1; j <= len(value); j++ {
				cur[j] = prev[j-1] && pattern[i] == value[j-1]
			}
		}
		prev = cur
	}
	return prev[len(value)]
}

func sortedIDs(ids []ID) []ID {
	out := append([]ID(nil), ids...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
