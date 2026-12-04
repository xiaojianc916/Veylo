package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"poietica/internal/domain"
)

// ErrNoWorkspace is returned when a tool needs a workspace but the thread has
// none.
var ErrNoWorkspace = errors.New("this thread has no workspace; choose a folder")

// Builtins returns the built-in tool set.
func Builtins() []Tool {
	return []Tool{
		readFileTool(),
		listDirTool(),
		searchTool(),
		writeFileTool(),
		editFileTool(),
		runCommandTool(),
		gitStatusTool(),
		gitDiffTool(),
	}
}

// BuiltinRegistry returns a registry with the built-ins.
func BuiltinRegistry() *Registry { return NewRegistry(Builtins()...) }

func readFileTool() Tool {
	return Tool{
		Name:        "read_file",
		Description: "Read a text file in the workspace. Returns numbered lines. Use offset and limit for large files.",
		Safety:      domain.SafetyRead,
		ReadOnly:    true,
		SideEffect:  "none",
		Permission:  "read",
		Risk:        "low",
		MaxOutput:   64 << 10,
		Parameters: ParamSchema(map[string]any{
			"path":   Prop("string", "File path, relative to the workspace (or absolute inside it)."),
			"offset": Prop("integer", "First line to return, 1-based. Defaults to 1."),
			"limit":  Prop("integer", "Maximum lines to return. Defaults to 400, maximum 2000."),
		}, "path"),
		Run: func(ctx context.Context, raw json.RawMessage, env Env) (string, error) {
			var args struct {
				Path   string `json:"path"`
				Offset int    `json:"offset"`
				Limit  int    `json:"limit"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			path, err := ResolvePath(env.Workspace, args.Path)
			if err != nil {
				return "", err
			}
			info, err := os.Stat(path)
			if err != nil {
				return "", err
			}
			if info.IsDir() {
				return "", fmt.Errorf("%s is a directory", args.Path)
			}
			if info.Size() > 4<<20 {
				return "", fmt.Errorf("%s is larger than 4 MB; use search_files or a shell command", args.Path)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return "", err
			}
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			offset := args.Offset
			if offset < 1 {
				offset = 1
			}
			limit := args.Limit
			if limit <= 0 {
				limit = 400
			}
			if limit > 2000 {
				limit = 2000
			}
			start := offset - 1
			if start >= len(lines) {
				return "", fmt.Errorf("offset %d is past the end (%d lines)", offset, len(lines))
			}
			end := min(start+limit, len(lines))
			var b strings.Builder
			for i := start; i < end; i++ {
				fmt.Fprintf(&b, "%6d\t%s\n", i+1, lines[i])
			}
			if end < len(lines) {
				fmt.Fprintf(&b, "… %d more lines\n", len(lines)-end)
			}
			return b.String(), nil
		},
	}
}

func listDirTool() Tool {
	return Tool{
		Name:        "list_directory",
		Description: "List the entries of a directory in the workspace, one per line. Directories end with '/'.",
		Safety:      domain.SafetyRead,
		ReadOnly:    true,
		SideEffect:  "none",
		Permission:  "read",
		Risk:        "low",
		MaxOutput:   32 << 10,
		Parameters: ParamSchema(map[string]any{
			"path":  Prop("string", "Directory path, relative to the workspace. Defaults to the workspace root."),
			"depth": Prop("integer", "How many levels to descend. Defaults to 1, maximum 3."),
		}),
		Run: func(ctx context.Context, raw json.RawMessage, env Env) (string, error) {
			var args struct {
				Path  string `json:"path"`
				Depth int    `json:"depth"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			root, err := ResolvePath(env.Workspace, args.Path)
			if err != nil {
				return "", err
			}
			depth := args.Depth
			if depth <= 0 {
				depth = 1
			}
			if depth > 3 {
				depth = 3
			}
			baseDepth := strings.Count(filepath.Clean(root), string(os.PathSeparator))
			var out []string
			err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil // unreadable entries are shown by their absence
				}
				if path == root {
					return nil
				}
				rel, _ := filepath.Rel(root, path)
				if d.IsDir() && (d.Name() == ".git" || d.Name() == ".mygo") {
					return filepath.SkipDir
				}
				name := strings.TrimPrefix(filepath.ToSlash(rel), "/")
				if d.IsDir() {
					name += "/"
				}
				out = append(out, name)
				if len(out) >= 400 {
					return errors.New("stop")
				}
				if d.IsDir() {
					cur := strings.Count(filepath.Clean(path), string(os.PathSeparator)) - baseDepth
					if cur >= depth {
						return filepath.SkipDir
					}
				}
				return nil
			})
			if err != nil && err.Error() != "stop" {
				return "", err
			}
			sort.Strings(out)
			text := strings.Join(out, "\n")
			if len(out) >= 400 {
				text += "\n… list truncated at 400 entries"
			}
			if text == "" {
				text = "(empty directory)"
			}
			return text, nil
		},
	}
}

func searchTool() Tool {
	return Tool{
		Name:        "search_files",
		Description: "Search text files in the workspace for a case-insensitive substring. Returns path:line: text matches.",
		Safety:      domain.SafetyRead,
		ReadOnly:    true,
		SideEffect:  "none",
		Permission:  "read",
		Risk:        "low",
		MaxOutput:   50 << 10,
		Parameters: ParamSchema(map[string]any{
			"query": Prop("string", "Text to look for."),
			"path":  Prop("string", "Directory to search. Defaults to the workspace root."),
			"glob":  Prop("string", "Optional file name pattern, such as *.go or *.md."),
		}, "query"),
		Run: func(ctx context.Context, raw json.RawMessage, env Env) (string, error) {
			var args struct {
				Query string `json:"query"`
				Path  string `json:"path"`
				Glob  string `json:"glob"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			if strings.TrimSpace(args.Query) == "" {
				return "", errors.New("query is required")
			}
			root, err := ResolvePath(env.Workspace, args.Path)
			if err != nil {
				return "", err
			}
			needle := strings.ToLower(args.Query)
			var out []string
			const maxMatches = 120
			err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if len(out) >= maxMatches {
					return filepath.SkipAll
				}
				if d.IsDir() {
					switch d.Name() {
					case ".git", ".mygo", "node_modules", "build", "dist", "target", ".venv", "__pycache__":
						if path != root {
							return filepath.SkipDir
						}
					}
					return nil
				}
				if args.Glob != "" {
					if ok, _ := filepath.Match(args.Glob, d.Name()); !ok {
						return nil
					}
				}
				info, err := d.Info()
				if err != nil || info.Size() > 2<<20 {
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil || looksBinary(data) {
					return nil
				}
				rel, _ := filepath.Rel(root, path)
				for i, line := range strings.Split(string(data), "\n") {
					if strings.Contains(strings.ToLower(line), needle) {
						line = strings.TrimRight(line, "\r")
						if len(line) > 240 {
							line = line[:240] + "…"
						}
						out = append(out, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(rel), i+1, strings.TrimSpace(line)))
						if len(out) >= maxMatches {
							return filepath.SkipAll
						}
					}
				}
				return nil
			})
			if err != nil && err != filepath.SkipAll {
				return "", err
			}
			if len(out) == 0 {
				return "No matches.", nil
			}
			text := strings.Join(out, "\n")
			if len(out) >= maxMatches {
				text += "\n… more matches omitted"
			}
			return limitText(text, 50_000), nil
		},
	}
}

func writeFileTool() Tool {
	return Tool{
		Name:        "write_file",
		Description: "Create or overwrite a text file in the workspace. Parent directories are created. This changes files and asks for approval unless auto-approval is on.",
		Safety:      domain.SafetyWrite,
		ReadOnly:    false,
		SideEffect:  "workspace",
		Permission:  "edit",
		Risk:        "medium",
		MaxOutput:   16 << 10,
		Parameters: ParamSchema(map[string]any{
			"path":    Prop("string", "File path, relative to the workspace."),
			"content": Prop("string", "The complete new contents of the file."),
		}, "path", "content"),
		Run: func(ctx context.Context, raw json.RawMessage, env Env) (string, error) {
			var args struct {
				Path    string `json:"path"`
				Content string `json:"content"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			path, err := ResolvePath(env.Workspace, args.Path)
			if err != nil {
				return "", err
			}
			if len(args.Content) > 512<<10 {
				return "", errors.New("content is larger than 512 KB")
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(path, []byte(args.Content), 0o644); err != nil {
				return "", err
			}
			return fmt.Sprintf("Wrote %d bytes to %s", len(args.Content), args.Path), nil
		},
	}
}

func editFileTool() Tool {
	return Tool{
		Name:        "edit_file",
		Description: "Replace an exact text fragment in a workspace file. Fails when the old text is missing or ambiguous, unless replace_all is true.",
		Safety:      domain.SafetyWrite,
		ReadOnly:    false,
		SideEffect:  "workspace",
		Permission:  "edit",
		Risk:        "medium",
		MaxOutput:   16 << 10,
		Parameters: ParamSchema(map[string]any{
			"path":        Prop("string", "File path, relative to the workspace."),
			"old":         Prop("string", "Exact text to replace."),
			"new":         Prop("string", "Replacement text."),
			"replace_all": Prop("boolean", "Replace every occurrence instead of requiring exactly one."),
		}, "path", "old", "new"),
		Run: func(ctx context.Context, raw json.RawMessage, env Env) (string, error) {
			var args struct {
				Path       string `json:"path"`
				Old        string `json:"old"`
				New        string `json:"new"`
				ReplaceAll bool   `json:"replace_all"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			if args.Old == "" {
				return "", errors.New("old text is required")
			}
			path, err := ResolvePath(env.Workspace, args.Path)
			if err != nil {
				return "", err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return "", err
			}
			text := string(data)
			n := strings.Count(text, args.Old)
			if n == 0 {
				return "", fmt.Errorf("old text was not found in %s", args.Path)
			}
			if n > 1 && !args.ReplaceAll {
				return "", fmt.Errorf("old text occurs %d times in %s; add surrounding context or set replace_all", n, args.Path)
			}
			if args.ReplaceAll {
				text = strings.ReplaceAll(text, args.Old, args.New)
			} else {
				text = strings.Replace(text, args.Old, args.New, 1)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				return "", err
			}
			return fmt.Sprintf("Replaced %d occurrence(s) in %s", n, args.Path), nil
		},
	}
}

func runCommandTool() Tool {
	return Tool{
		Name:            "run_command",
		Description:     "Run a non-interactive shell command in the workspace and return its combined stdout/stderr. Always asks for approval unless auto-approval is on.",
		Safety:          domain.SafetyShell,
		ReadOnly:        false,
		SideEffect:      "system",
		Permission:      "shell",
		Risk:            "high",
		DestructiveFunc: dangerousCommand,
		Timeout:         5 * time.Minute,
		MaxOutput:       60 << 10,
		Parameters: ParamSchema(map[string]any{
			"command":     Prop("string", "Command line to run."),
			"timeout_sec": Prop("integer", "Timeout in seconds. Defaults to 60, maximum 300."),
		}, "command"),
		Run: func(ctx context.Context, raw json.RawMessage, env Env) (string, error) {
			var args struct {
				Command    string `json:"command"`
				TimeoutSec int    `json:"timeout_sec"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			if strings.TrimSpace(args.Command) == "" {
				return "", errors.New("command is required")
			}
			if env.Workspace == "" {
				return "", ErrNoWorkspace
			}
			timeout := args.TimeoutSec
			if timeout <= 0 {
				timeout = 60
			}
			if timeout > 300 {
				timeout = 300
			}
			ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
			defer cancel()
			cmd := shellCommand(ctx, args.Command)
			cmd.Dir = env.Workspace
			out, err := cmd.CombinedOutput()
			text := limitText(string(out), 60_000)
			if err != nil {
				if ctx.Err() == context.DeadlineExceeded {
					return text, fmt.Errorf("command timed out after %ds", timeout)
				}
				return text, fmt.Errorf("command failed: %w", err)
			}
			if strings.TrimSpace(text) == "" {
				return "(no output)", nil
			}
			return text, nil
		},
	}
}

func gitStatusTool() Tool {
	return Tool{
		Name:        "git_status",
		Description: "Show the workspace's git status in porcelain form, including the current branch.",
		Safety:      domain.SafetyRead,
		ReadOnly:    true,
		SideEffect:  "none",
		Permission:  "read",
		Risk:        "low",
		MaxOutput:   30 << 10,
		Parameters:  ParamSchema(nil),
		Run: func(ctx context.Context, raw json.RawMessage, env Env) (string, error) {
			if env.Workspace == "" {
				return "", ErrNoWorkspace
			}
			branch, _ := runGit(ctx, env.Workspace, "rev-parse", "--abbrev-ref", "HEAD")
			status, err := runGit(ctx, env.Workspace, "status", "--porcelain=v1", "--branch")
			if err != nil {
				return "", err
			}
			var b strings.Builder
			if strings.TrimSpace(branch) != "" {
				fmt.Fprintf(&b, "branch: %s\n", strings.TrimSpace(branch))
			}
			b.WriteString(status)
			if strings.TrimSpace(status) == "" {
				return "Working tree clean.", nil
			}
			return limitText(b.String(), 30_000), nil
		},
	}
}

func gitDiffTool() Tool {
	return Tool{
		Name:        "git_diff",
		Description: "Show the workspace's unstaged (or staged) git diff, optionally for one path.",
		Safety:      domain.SafetyRead,
		ReadOnly:    true,
		SideEffect:  "none",
		Permission:  "read",
		Risk:        "low",
		MaxOutput:   60 << 10,
		Parameters: ParamSchema(map[string]any{
			"path":   Prop("string", "Optional path to diff."),
			"staged": Prop("boolean", "Diff the index instead of the working tree."),
		}),
		Run: func(ctx context.Context, raw json.RawMessage, env Env) (string, error) {
			var args struct {
				Path   string `json:"path"`
				Staged bool   `json:"staged"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			if env.Workspace == "" {
				return "", ErrNoWorkspace
			}
			argv := []string{"diff", "--no-color"}
			if args.Staged {
				argv = append(argv, "--cached")
			}
			if args.Path != "" {
				argv = append(argv, "--", args.Path)
			}
			out, err := runGit(ctx, env.Workspace, argv...)
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(out) == "" {
				return "No changes.", nil
			}
			return limitText(out, 60_000), nil
		},
	}
}

// ResolvePath confines p to workspace.
func ResolvePath(workspace, p string) (string, error) {
	if strings.TrimSpace(workspace) == "" {
		return "", ErrNoWorkspace
	}
	ws, err := filepath.Abs(workspace)
	if err != nil {
		return "", err
	}
	ws = filepath.Clean(ws)
	if p == "" {
		p = "."
	}
	var full string
	if filepath.IsAbs(p) {
		full = filepath.Clean(p)
	} else {
		full = filepath.Clean(filepath.Join(ws, p))
	}
	if !within(ws, full) {
		return "", fmt.Errorf("path %q is outside the workspace", p)
	}
	// Resolve symlinks for paths that exist, so a link cannot lead outside.
	if resolved, err := filepath.EvalSymlinks(full); err == nil && !within(ws, resolved) {
		return "", fmt.Errorf("path %q resolves outside the workspace", p)
	}
	return full, nil
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

func shellCommand(ctx context.Context, command string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.CommandContext(ctx, "cmd", "/C", command)
	}
	return exec.CommandContext(ctx, "/bin/sh", "-c", command)
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

func looksBinary(data []byte) bool {
	n := min(len(data), 512)
	for i := 0; i < n; i++ {
		if data[i] == 0 {
			return true
		}
	}
	return false
}

func limitText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n… output truncated at " + strconv.Itoa(max) + " bytes"
}

var dangerousPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)rm\s+(-[a-z]*[rf][a-z]*\s+)+/`),
	regexp.MustCompile(`(?i)rm\s+-rf`),
	regexp.MustCompile(`(?i)git\s+reset\s+--hard`),
	regexp.MustCompile(`(?i)git\s+clean\s+-[a-z]*f`),
	regexp.MustCompile(`(?i)git\s+push\s+(--force|-f)`),
	regexp.MustCompile(`(?i)(del|erase)\s+/s`),
	regexp.MustCompile(`(?i)rmdir\s+/s`),
	regexp.MustCompile(`(?i)format\s+[a-z]:`),
	regexp.MustCompile(`(?i)shutdown`),
	regexp.MustCompile(`(?i)taskkill`),
	regexp.MustCompile(`(?i)dd\s+if=`),
	regexp.MustCompile(`(?i)mkfs`),
	regexp.MustCompile(`(?i)chmod\s+-R\s+777`),
	regexp.MustCompile(`(?i)\|\s*(sh|bash|powershell)`),
	regexp.MustCompile(`(?i)curl[^
]*\|\s*(sh|bash)`),
	regexp.MustCompile(`(?i)wget[^
]*\|\s*(sh|bash)`),
	regexp.MustCompile(`(?i)>\s*/dev/sd`),
	regexp.MustCompile(`(?i)diskpart`),
	regexp.MustCompile(`(?i)reg\s+delete`),
}

// dangerousCommand classifies a shell command line for Guarded mode and the
// permission service. It is a prompt trigger, not a sandbox.
func dangerousCommand(args json.RawMessage) bool {
	var a struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return false
	}
	cmd := strings.TrimSpace(a.Command)
	if cmd == "" {
		return false
	}
	for _, re := range dangerousPatterns {
		if re.MatchString(cmd) {
			return true
		}
	}
	return false
}
