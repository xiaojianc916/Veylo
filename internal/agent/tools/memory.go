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

	"poietica/internal/agent/tool"
)

const maxMemoryBytes = 64 << 10

func memorySpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/memory/memory", Title: "Memory",
		Description: "Read, write or list durable notes. User memory lives in the data directory; project memory lives in the workspace's .poietica/memory.",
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
			"action":{"type":"string","enum":["read","write","list"]},
			"scope":{"type":"string","enum":["user","project"],"description":"Defaults to user"},
			"name":{"type":"string","description":"Note name, such as build-notes. The .md suffix is added when missing."},
			"content":{"type":"string","description":"Full replacement text for write"}
		}
	}`)
}

// memoryTool is the write half of the memory system: the prompt carries the
// index, and detailed notes are read or written here. Writes also rebuild the
// index so the next turn can find the note.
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
	case "write":
		if strings.TrimSpace(stringArg(m, "content")) == "" {
			return tool.Plan{}, fmt.Errorf("content is required for write")
		}
		return tool.Plan{
			Effects:  tool.EffectWrite,
			Targets:  []tool.Target{pathTarget(path)},
			Access:   []tool.Access{{Key: "memory:" + scope, Mode: tool.AccessWrite, Exclusive: true}},
			Tracking: tool.Tracking{Level: tool.TrackingExact, Paths: []string{path}},
		}, nil
	case "read", "list":
		return tool.Plan{
			Effects: tool.EffectRead,
			Targets: []tool.Target{pathTarget(memoryRoot(env, scope))},
			Access:  []tool.Access{{Key: "memory:" + scope, Mode: tool.AccessRead}},
		}, nil
	}
	return tool.Plan{}, fmt.Errorf("action must be read, write or list")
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
	case "write":
		if err := os.MkdirAll(root, 0o755); err != nil {
			return tool.ErrorResult(fmt.Sprintf("Cannot create the memory directory: %v", err)), nil
		}
		content := stringArg(m, "content")
		if len(content) > maxMemoryBytes {
			return tool.ErrorResult(fmt.Sprintf("Memory content is %d bytes; the limit is %d.", len(content), maxMemoryBytes)), nil
		}
		if err := os.WriteFile(memoryPath(env, scope, name), []byte(content), 0o644); err != nil {
			return tool.ErrorResult(fmt.Sprintf("Cannot write the memory: %v", err)), nil
		}
		if err := rebuildMemoryIndex(root); err != nil {
			return tool.ErrorResult(fmt.Sprintf("Memory written, but the index could not be rebuilt: %v", err)), nil
		}
		return tool.TextResult(fmt.Sprintf("Wrote %s memory %q.", scope, name)), nil
	case "list":
		names, err := memoryNames(root)
		if err != nil {
			return tool.ErrorResult(fmt.Sprintf("Cannot list memories: %v", err)), nil
		}
		if len(names) == 0 {
			return tool.TextResult(fmt.Sprintf("No %s memories.", scope)), nil
		}
		return tool.TextResult("Memories:\n- " + strings.Join(names, "\n- ")), nil
	}
	return tool.ErrorResult("action must be read, write or list"), nil
}

// memoryLocation validates action-specific arguments and returns the scope and
// canonical note name.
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
	if strings.ToLower(stringArg(m, "action")) == "list" {
		return scope, "", nil
	}
	name, err := memoryName(stringArg(m, "name"))
	if err != nil {
		return "", "", err
	}
	return scope, name, nil
}

// memoryName rejects anything that could escape the memory directory. Names
// are flat: no separators, no parent references, .md appended when missing.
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
		return filepath.Join(env.WorkspaceRoot, ".poietica", "memory")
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
