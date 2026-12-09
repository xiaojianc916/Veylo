package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"veylo/internal/agent/tool"
)

const maxMemoryBytes = 64 << 10

func memorySpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/memory/memory", Title: "Memory",
		Description: "Read, write or list durable notes. User memory lives in the data directory; project memory lives in the workspace's .veylo/memory.",
		MaxEffects:  tool.EffectRead | tool.EffectWrite,
		Schema:      memorySchema(), MaxOutput: maxMemoryBytes,
		Timeout: 10 * time.Second,
	}
}

func memorySchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"required":["action"],
		"properties":{
			"action":{"type":"string","enum":["read","write","append","delete","list","search"]},
			"scope":{"type":"string","enum":["user","project"],"description":"Defaults to user"},
			"name":{"type":"string","description":"Note name, such as build-notes. The .md suffix is added when missing."},
			"content":{"type":"string","description":"Text for write or append"},
			"query":{"type":"string","description":"Words to match for search"}
		}
	}`)
}

// memoryTool is the write half of the memory system: the prompt carries the
// index, and notes are read or written here. Writes rebuild the index so the
// next turn can find the note.
type memoryTool struct{}

func (memoryTool) Spec() tool.Spec { return memorySpec() }

func (memoryTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	scope, name, err := memoryLocation(env, m)
	if err != nil {
		return tool.Plan{}, err
	}
	path := memoryPath(env, scope, name)
	switch strings.ToLower(stringArg(m, "action")) {
	case "write", "append":
		if strings.TrimSpace(stringArg(m, "content")) == "" {
			return tool.Plan{}, fmt.Errorf("content is required for write and append")
		}
		return tool.Plan{
			Effects:  tool.EffectWrite,
			Targets:  []tool.Target{pathTarget(path)},
			Access:   []tool.Access{{Key: "memory:" + scope, Mode: tool.AccessWrite, Exclusive: true}},
			Tracking: tool.Tracking{Level: tool.TrackingExact, Paths: []string{path}},
		}, nil
	case "delete":
		return tool.Plan{
			Effects:  tool.EffectWrite | tool.EffectDestructive,
			Targets:  []tool.Target{pathTarget(path)},
			Access:   []tool.Access{{Key: "memory:" + scope, Mode: tool.AccessWrite, Exclusive: true}},
			Tracking: tool.Tracking{Level: tool.TrackingExact, Paths: []string{path}},
		}, nil
	case "read", "list", "search":
		return tool.Plan{
			Effects: tool.EffectRead,
			Targets: []tool.Target{pathTarget(memoryRoot(env, scope))},
			Access:  []tool.Access{{Key: "memory:" + scope, Mode: tool.AccessRead}},
		}, nil
	}
	return tool.Plan{}, fmt.Errorf("action must be read, write, append, delete, list or search")
}

func (memoryTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	scope, name, err := memoryLocation(env, m)
	if err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	root := memoryRoot(env, scope)
	switch strings.ToLower(stringArg(m, "action")) {
	case "read":
		data, err := os.ReadFile(memoryPath(env, scope, name))
		if err != nil {
			return tool.ErrorResult(fmt.Sprintf("No memory named %q in %s scope.", name, scope)), nil
		}
		return tool.TextResult(string(data)), nil
	case "write", "append":
		if err := os.MkdirAll(root, 0o755); err != nil {
			return tool.ErrorResult(fmt.Sprintf("Cannot create the memory directory: %v", err)), nil
		}
		content := stringArg(m, "content")
		target := memoryPath(env, scope, name)
		if strings.EqualFold(stringArg(m, "action"), "append") {
			if existing, err := os.ReadFile(target); err == nil && len(existing) > 0 {
				content = strings.TrimRight(string(existing), "\n") + "\n\n" + content
			}
		}
		if len(content) > maxMemoryBytes {
			return tool.ErrorResult(fmt.Sprintf("Memory content is %d bytes; the limit is %d.", len(content), maxMemoryBytes)), nil
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			return tool.ErrorResult(fmt.Sprintf("Cannot write the memory: %v", err)), nil
		}
		if err := rebuildMemoryIndex(root); err != nil {
			return tool.ErrorResult(fmt.Sprintf("Memory written, but the index could not be rebuilt: %v", err)), nil
		}
		return tool.TextResult(fmt.Sprintf("Wrote %s memory %q.", scope, name)), nil
	case "delete":
		if err := os.Remove(memoryPath(env, scope, name)); err != nil {
			if os.IsNotExist(err) {
				return tool.ErrorResult(fmt.Sprintf("No memory named %q in %s scope.", name, scope)), nil
			}
			return tool.ErrorResult(fmt.Sprintf("Cannot delete the memory: %v", err)), nil
		}
		if err := rebuildMemoryIndex(root); err != nil {
			return tool.ErrorResult(fmt.Sprintf("Memory deleted, but the index could not be rebuilt: %v", err)), nil
		}
		return tool.TextResult(fmt.Sprintf("Deleted %s memory %q.", scope, name)), nil
	case "list":
		names, err := memoryNames(root)
		if err != nil {
			return tool.ErrorResult(fmt.Sprintf("Cannot list memories: %v", err)), nil
		}
		if len(names) == 0 {
			return tool.TextResult(fmt.Sprintf("No %s memories.", scope)), nil
		}
		return tool.TextResult("Memories:\n- " + strings.Join(names, "\n- ")), nil
	case "search":
		query := strings.TrimSpace(stringArg(m, "query"))
		if query == "" {
			return tool.ErrorResult("query is required for search"), nil
		}
		matches, err := searchMemories(root, query, 5)
		if err != nil {
			return tool.ErrorResult(fmt.Sprintf("Cannot search memories: %v", err)), nil
		}
		if len(matches) == 0 {
			return tool.TextResult(fmt.Sprintf("No %s memory matches %q.", scope, query)), nil
		}
		return tool.TextResult(strings.Join(matches, "\n\n")), nil
	}
	return tool.ErrorResult("action must be read, write, append, delete, list or search"), nil
}

// searchMemories scores notes by how many query terms they contain and returns
// the best matches with a short excerpt around the first hit.
func searchMemories(root, query string, limit int) ([]string, error) {
	names, err := memoryNames(root)
	if err != nil {
		return nil, err
	}
	terms := memoryTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	type scored struct {
		name  string
		score int
		body  string
	}
	var ranked []scored
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(root, name+".md"))
		if err != nil {
			continue
		}
		body := string(data)
		lower := strings.ToLower(body)
		score := 0
		for _, term := range terms {
			score += strings.Count(lower, term)
		}
		if score > 0 {
			ranked = append(ranked, scored{name: name, score: score, body: body})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score == ranked[j].score {
			return ranked[i].name < ranked[j].name
		}
		return ranked[i].score > ranked[j].score
	})
	if limit > 0 && len(ranked) > limit {
		ranked = ranked[:limit]
	}
	out := make([]string, 0, len(ranked))
	for _, match := range ranked {
		out = append(out, fmt.Sprintf("%s.md (score %d)\n%s", match.name, match.score, memoryExcerpt(match.body, terms)))
	}
	return out, nil
}

func memoryTerms(query string) []string {
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127)
	})
	var out []string
	for _, field := range fields {
		if len([]rune(field)) >= 2 {
			out = append(out, field)
		}
	}
	return out
}

func memoryExcerpt(body string, terms []string) string {
	lines := strings.Split(body, "\n")
	for _, line := range lines {
		lower := strings.ToLower(line)
		for _, term := range terms {
			if strings.Contains(lower, term) {
				if len([]rune(line)) > 240 {
					line = string([]rune(line)[:240]) + "…"
				}
				return strings.TrimSpace(line)
			}
		}
	}
	return firstLine(body)
}

func memoryLocation(env tool.Env, m map[string]any) (string, string, error) {
	scope := strings.ToLower(strings.TrimSpace(stringArg(m, "scope")))
	if scope == "" {
		scope = "user"
	}
	if scope != "user" && scope != "project" {
		return "", "", fmt.Errorf("scope must be user or project")
	}
	if scope == "project" && strings.TrimSpace(env.WorkspaceRoot) == "" {
		return "", "", fmt.Errorf("project memory needs a workspace")
	}
	if scope == "user" && strings.TrimSpace(env.MemoryDir) == "" {
		return "", "", fmt.Errorf("user memory is not available in this session")
	}
	switch strings.ToLower(stringArg(m, "action")) {
	case "list", "search":
		return scope, "", nil
	}
	name, err := memoryName(stringArg(m, "name"))
	if err != nil {
		return "", "", err
	}
	return scope, name, nil
}

// memoryName rejects anything that could escape the memory directory; names are
// flat, with no separators or parent references.
func memoryName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("name is required")
	}
	if !strings.HasSuffix(strings.ToLower(name), ".md") {
		name += ".md"
	}
	stem := strings.TrimSuffix(name, ".md")
	if stem == "" || len(stem) > 64 {
		return "", fmt.Errorf("name must be 1-64 characters")
	}
	for _, r := range stem {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return "", fmt.Errorf("name may only contain letters, digits, dots, hyphens and underscores")
		}
	}
	if stem == "." || stem == ".." {
		return "", fmt.Errorf("invalid name")
	}
	return stem + ".md", nil
}

func memoryRoot(env tool.Env, scope string) string {
	if scope == "project" {
		return filepath.Join(env.WorkspaceRoot, ".veylo", "memory")
	}
	return env.MemoryDir
}

func memoryPath(env tool.Env, scope, name string) string {
	return filepath.Join(memoryRoot(env, scope), name)
}

// memoryNames lists note files, excluding the index itself.
func memoryNames(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		if strings.EqualFold(e.Name(), "MEMORY.md") {
			continue
		}
		out = append(out, strings.TrimSuffix(e.Name(), ".md"))
	}
	sort.Strings(out)
	return out, nil
}

// rebuildMemoryIndex writes MEMORY.md as one line per note, using the note's
// first non-empty line as its description.
func rebuildMemoryIndex(root string) error {
	names, err := memoryNames(root)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Memory index\n\n")
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(root, name+".md"))
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "- %s: %s\n", name, firstLine(string(data)))
	}
	return os.WriteFile(filepath.Join(root, "MEMORY.md"), []byte(b.String()), 0o644)
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(strings.TrimPrefix(line, "#")); line != "" {
			if len([]rune(line)) > 100 {
				line = string([]rune(line)[:100])
			}
			return line
		}
	}
	return "(empty)"
}
