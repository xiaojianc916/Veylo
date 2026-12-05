package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"poietica/internal/agent/tool"
	"poietica/internal/kit/errs"
)

// globTool lists files matching a pattern.
type globTool struct{}

func (globTool) Spec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/glob", Title: "Glob", MaxEffects: tool.EffectRead,
		Description: "List files under the workspace matching a glob pattern (supports **).",
		Schema: json.RawMessage(`{
			"type":"object","required":["pattern"],
			"properties":{"pattern":{"type":"string"},"path":{"type":"string"}}
		}`),
		MaxOutput: 32 << 10,
	}
}

func (globTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	root := stringArg(m, "path")
	return tool.Plan{
		Effects:  tool.EffectRead,
		Targets:  []tool.Target{pathTarget(root)},
		Access:   []tool.Access{fsAccess(resolve(env, root), tool.AccessRead)},
		Tracking: tool.Tracking{Level: tool.TrackingNone},
	}, nil
}

func (globTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	pattern := stringArg(m, "pattern")
	if pattern == "" {
		return tool.ErrorResult("pattern is required"), nil
	}
	base := resolve(env, stringArg(m, "path"))
	var matches []string
	err := walkWorkspace(base, func(path string, info os.FileInfo) error {
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return nil
		}
		if globPath(pattern, filepath.ToSlash(rel)) {
			matches = append(matches, filepath.ToSlash(rel))
			if len(matches) >= 1000 {
				return filepath.SkipAll
			}
		}
		return nil
	})
	if err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	if len(matches) == 0 {
		return tool.TextResult("No files matched."), nil
	}
	return tool.TextResult(strings.Join(matches, "\n") + fmt.Sprintf("\n\n%d files", len(matches))), nil
}

// grepTool searches file contents.
type grepTool struct{}

func (grepTool) Spec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/grep", Title: "Grep", MaxEffects: tool.EffectRead,
		Description: "Search file contents with a regular expression.",
		Schema: json.RawMessage(`{
			"type":"object","required":["pattern"],
			"properties":{
				"pattern":{"type":"string"},
				"path":{"type":"string"},
				"glob":{"type":"string"}
			}
		}`),
		MaxOutput: 48 << 10,
	}
}

func (grepTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	root := stringArg(m, "path")
	return tool.Plan{
		Effects:  tool.EffectRead,
		Targets:  []tool.Target{pathTarget(root)},
		Access:   []tool.Access{fsAccess(resolve(env, root), tool.AccessRead)},
		Tracking: tool.Tracking{Level: tool.TrackingNone},
	}, nil
}

func (grepTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	pattern := stringArg(m, "pattern")
	re, err := regexp.Compile(pattern)
	if err != nil {
		return tool.ErrorResult(errs.Newf(errs.ErrInvalid, "invalid pattern: %v", err).Error()), nil
	}
	glob := stringArg(m, "glob")
	base := resolve(env, stringArg(m, "path"))
	var out strings.Builder
	matches := 0
	walkErr := walkWorkspace(base, func(path string, info os.FileInfo) error {
		if info.Size() > 2<<20 {
			return nil
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if glob != "" && !globPath(glob, relSlash) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || strings.ContainsRune(string(data), 0) {
			return nil // unreadable or binary
		}
		for i, line := range strings.Split(string(data), "\n") {
			if re.MatchString(line) {
				fmt.Fprintf(&out, "%s:%d:%s\n", relSlash, i+1, strings.TrimSpace(line))
				matches++
				if matches >= 200 {
					return filepath.SkipAll
				}
			}
		}
		return nil
	})
	if walkErr != nil {
		return tool.ErrorResult(walkErr.Error()), nil
	}
	if matches == 0 {
		return tool.TextResult("No matches."), nil
	}
	return tool.TextResult(out.String() + fmt.Sprintf("\n%d matches", matches)), nil
}

// walkWorkspace walks files, skipping VCS and dependency directories.
func walkWorkspace(root string, fn func(path string, info os.FileInfo) error) error {
	if root == "" {
		root = "."
	}
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "node_modules", "vendor", ".poietica":
				return filepath.SkipDir
			}
			return nil
		}
		return fn(path, info)
	})
}

// globPath matches a slash-separated relative path against a glob with **.
func globPath(pattern, path string) bool {
	return matchSegments(strings.Split(strings.TrimPrefix(pattern, "./"), "/"), strings.Split(path, "/"))
}

func matchSegments(pat, path []string) bool {
	if len(pat) == 0 {
		return len(path) == 0
	}
	if pat[0] == "**" {
		if matchSegments(pat[1:], path) {
			return true
		}
		return len(path) > 0 && matchSegments(pat, path[1:])
	}
	if len(path) == 0 {
		return false
	}
	ok, err := filepath.Match(pat[0], path[0])
	if err != nil || !ok {
		return false
	}
	return matchSegments(pat[1:], path[1:])
}
