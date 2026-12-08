// Package tools holds the built-in tools. Every tool declares a plan before it
// runs: effects, structured targets, access keys and tracking level. Tools
// never check permissions themselves; the executor's policy layer does that.
package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"veylo/internal/agent/policy/shellparse"
	"veylo/internal/agent/tool"
)

// Options carries the optional ports a builtin needs. The composition root
// supplies the resident PowerShell parser; a zero Options keeps the pure
// tokenizer fallback.
type Options struct {
	PowerShell shellparse.PowerShellParser
}

func Register(reg *tool.Registry) error { return RegisterWith(reg, Options{}) }

// RegisterWith registers the builtins with the given ports.
func RegisterWith(reg *tool.Registry, o Options) error {
	for _, t := range builtins(o) {
		if err := reg.Add(t); err != nil {
			return err
		}
	}
	return nil
}

func Builtins() []tool.Tool { return builtins(Options{}) }

func builtins(o Options) []tool.Tool {
	return []tool.Tool{
		readTool{}, writeTool{}, editTool{}, shellTool{ps: o.PowerShell}, globTool{}, grepTool{},
		fetchTool{}, skillTool{}, memoryTool{}, taskTool{}, askTool{}, planTool{}, todoTool{},
		toolSearchTool{},
	}
}

// resolve turns a tool path into an absolute one under the workspace.
func resolve(env tool.Env, path string) string {
	if path == "" {
		return env.WorkspaceRoot
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	if env.WorkspaceRoot == "" {
		return filepath.Clean(path)
	}
	return filepath.Join(env.WorkspaceRoot, path)
}

func decodeArgs(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("arguments: %w", err)
	}
	return m, nil
}

func stringArg(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func intArg(m map[string]any, key string, def int) int {
	v, ok := m[key].(float64)
	if !ok {
		return def
	}
	return int(v)
}

func boolArg(m map[string]any, key string, def bool) bool {
	v, ok := m[key].(bool)
	if !ok {
		return def
	}
	return v
}

func pathTarget(path string) tool.Target {
	return tool.Target{Kind: tool.TargetPath, Value: path}
}

func fsAccess(path string, mode tool.AccessMode) tool.Access {
	return tool.Access{Key: "fs:" + filepath.ToSlash(filepath.Clean(path)), Mode: mode}
}

func readSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"required":["path"],
		"properties":{
			"path":{"type":"string","description":"File path, relative to the workspace or absolute"},
			"offset":{"type":"integer","minimum":0},
			"limit":{"type":"integer","minimum":1}
		}
	}`)
}

func readToolSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/read", Title: "Read file", MaxEffects: tool.EffectRead,
		Description: "Read a file from the workspace. Returns its text with line numbers.",
		Schema:      readSchema(), MaxOutput: 256 << 10,
		Timeout: 30 * time.Second,
	}
}

type readTool struct{}

func (readTool) Spec() tool.Spec { return readToolSpec() }

func (readTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	path := stringArg(m, "path")
	return tool.Plan{
		Effects:  tool.EffectRead,
		Targets:  []tool.Target{pathTarget(path)},
		Access:   []tool.Access{fsAccess(resolve(env, path), tool.AccessRead)},
		Tracking: tool.Tracking{Level: tool.TrackingNone},
	}, nil
}

func (readTool) Run(ctx context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	abs := resolve(env, stringArg(m, "path"))
	data, err := os.ReadFile(abs)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot read %s: %v", stringArg(m, "path"), err)), nil
	}
	if env.ReadStates != nil {
		env.ReadStates.MarkRead(abs, hashBytes(data))
	}
	offset := intArg(m, "offset", 1)
	if offset < 1 {
		offset = 1
	}
	limit := intArg(m, "limit", 0)
	lines := strings.Split(string(data), "\n")
	start := offset - 1
	if start >= len(lines) {
		return tool.TextResult(""), nil
	}
	end := len(lines)
	if limit > 0 && start+limit < end {
		end = start + limit
	}
	var b strings.Builder
	for i := start; i < end; i++ {
		fmt.Fprintf(&b, "%6d\t%s\n", i+1, lines[i])
	}
	return tool.TextResult(b.String()), nil
}

type writeTool struct{}

func (writeTool) Spec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/write", Title: "Write file", MaxEffects: tool.EffectWrite,
		Description: "Create or replace a file with the given content.",
		Schema: json.RawMessage(`{
			"type":"object","required":["path","content"],
			"properties":{"path":{"type":"string"},"content":{"type":"string"}}
		}`),
		MaxOutput: 4 << 10, Timeout: 30 * time.Second,
	}
}

func (writeTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	path := stringArg(m, "path")
	return tool.Plan{
		Effects:  tool.EffectWrite,
		Targets:  []tool.Target{pathTarget(path)},
		Access:   []tool.Access{fsAccess(resolve(env, path), tool.AccessWrite)},
		Tracking: tool.Tracking{Level: tool.TrackingExact, Paths: []string{path}},
	}, nil
}

func (writeTool) Run(ctx context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	path := stringArg(m, "path")
	content := stringArg(m, "content")
	abs := resolve(env, path)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	return tool.TextResult(fmt.Sprintf("Wrote %d bytes to %s", len(content), path)), nil
}

type editTool struct{}

func (editTool) Spec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/edit", Title: "Edit file", MaxEffects: tool.EffectWrite,
		Description: "Replace exactly one occurrence of oldText with newText in a file.",
		Schema: json.RawMessage(`{
			"type":"object","required":["path","oldText","newText"],
			"properties":{"path":{"type":"string"},"oldText":{"type":"string","minLength":1},"newText":{"type":"string"}}
		}`),
		MaxOutput: 8 << 10, Timeout: 30 * time.Second,
	}
}

func (editTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	path := stringArg(m, "path")
	preview, _ := json.Marshal(map[string]string{
		"old": stringArg(m, "oldText"), "new": stringArg(m, "newText"),
	})
	return tool.Plan{
		Effects:  tool.EffectWrite,
		Targets:  []tool.Target{pathTarget(path)},
		Access:   []tool.Access{fsAccess(resolve(env, path), tool.AccessWrite)},
		Tracking: tool.Tracking{Level: tool.TrackingExact, Paths: []string{path}},
		Preview:  preview,
	}, nil
}

func (editTool) Run(ctx context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	path := stringArg(m, "path")
	oldText := stringArg(m, "oldText")
	newText := stringArg(m, "newText")
	abs := resolve(env, path)
	data, err := os.ReadFile(abs)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot read %s: %v", path, err)), nil
	}
	count := strings.Count(string(data), oldText)
	switch {
	case count == 0:
		return tool.ErrorResult("oldText was not found; read the file and try again"), nil
	case count > 1:
		return tool.ErrorResult(fmt.Sprintf("oldText appears %d times; include more context so the edit is unique", count)), nil
	}
	updated := strings.Replace(string(data), oldText, newText, 1)
	if err := os.WriteFile(abs, []byte(updated), 0o644); err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	return tool.TextResult(fmt.Sprintf("Edited %s (replaced %d bytes with %d)", path, len(oldText), len(newText))), nil
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
