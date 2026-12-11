package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"veylo/internal/agent/tool"
	"veylo/internal/kit/errs"
)

const (
	globMaxResults   = 100
	globWalkLimit    = 20000
	grepDefaultLimit = 250
	grepMaxFileBytes = 4 << 20
	// grepScanLimit bounds work on a pathological tree before head_limit has
	// a chance to apply.
	grepScanLimit = 10000
)

// ---------------------------------------------------------------- Glob

func globSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/glob", Title: "Glob", MaxEffects: tool.EffectRead, Untrusted: true,
		Description: "Fast file pattern matching. Supports glob patterns like \"**/*.js\" or \"src/**/*.ts\". Returns matching file paths sorted by modification time.",
		Schema: json.RawMessage(`{
			"type":"object","required":["pattern"],
			"properties":{
				"pattern":{"type":"string","description":"The glob pattern to match files against"},
				"path":{"type":"string","description":"The directory to search in. Defaults to the working directory."}
			}
		}`),
		MaxOutput: 100_000,
		Timeout:   30 * time.Second,
	}
}

type globTool struct{}

func (globTool) Spec() tool.Spec { return globSpec() }

func (globTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	pattern := aliasString(m, "pattern")
	if pattern == "" {
		return tool.Plan{}, errs.Newf(errs.ErrInvalid, "pattern is required")
	}
	root := aliasString(m, "path")
	return tool.Plan{
		Effects:  tool.EffectRead,
		Targets:  []tool.Target{pathTarget(root)},
		Access:   []tool.Access{fsAccess(resolve(env, root), tool.AccessRead)},
		Tracking: tool.Tracking{Level: tool.TrackingNone},
	}, nil
}

type globMatch struct {
	rel   string
	mtime time.Time
}

func (globTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	pattern := aliasString(m, "pattern")
	if pattern == "" {
		return tool.ErrorResult("pattern is required"), nil
	}
	base := resolve(env, aliasString(m, "path"))
	var matches []globMatch
	err := walkWorkspace(base, func(path string, info os.FileInfo) error {
		relSlash := displayRel(path, env.WorkspaceRoot, base)
		searchRel := relSlash
		if rel, err := filepath.Rel(base, path); err == nil {
			searchRel = filepath.ToSlash(rel)
		}
		if !globPath(pattern, searchRel) && !globPath(pattern, relSlash) {
			return nil
		}
		matches = append(matches, globMatch{rel: relSlash, mtime: info.ModTime()})
		if len(matches) >= globWalkLimit {
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].mtime.Equal(matches[j].mtime) {
			return matches[i].rel < matches[j].rel
		}
		return matches[i].mtime.After(matches[j].mtime)
	})
	truncated := false
	if len(matches) > globMaxResults {
		matches = matches[:globMaxResults]
		truncated = true
	}
	if len(matches) == 0 {
		return tool.TextResult("No files found"), nil
	}
	lines := make([]string, 0, len(matches)+1)
	for _, match := range matches {
		lines = append(lines, match.rel)
	}
	if truncated {
		lines = append(lines, "(Results are truncated. Consider using a more specific path or pattern.)")
	}
	return tool.TextResult(strings.Join(lines, "\n")), nil
}

// ---------------------------------------------------------------- Grep

func grepSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/grep", Title: "Grep", MaxEffects: tool.EffectRead, Untrusted: true,
		Description: "Content search built on ripgrep-like semantics. Prefer this over `grep`/`rg` via Bash — results integrate with the permission UI and file links.\n\n" +
			"- Full regex syntax (e.g. \"log.*Error\", \"function\\\\s+\\\\w+\"). Ripgrep, not grep — escape literal braces (`interface\\{\\}`).\n" +
			"- Filter with `glob` (e.g. \"**/*.tsx\") or `type` (e.g. \"js\", \"py\", \"rust\").\n" +
			"- `output_mode`: \"content\" (matching lines), \"files_with_matches\" (paths only, default), or \"count\".\n" +
			"- `multiline: true` for patterns that span lines.",
		Schema: json.RawMessage(`{
			"type":"object","required":["pattern"],
			"properties":{
				"pattern":{"type":"string","description":"The regular expression pattern to search for in file contents"},
				"path":{"type":"string","description":"File or directory to search. Defaults to the working directory."},
				"glob":{"type":"string","description":"Glob pattern to filter files (e.g. \"*.js\", \"*.{ts,tsx}\")."},
				"output_mode":{"type":"string","enum":["content","files_with_matches","count"],"description":"Output mode. Defaults to files_with_matches."},
				"-B":{"type":"integer","minimum":0,"description":"Lines to show before each match."},
				"-A":{"type":"integer","minimum":0,"description":"Lines to show after each match."},
				"-C":{"type":"integer","minimum":0,"description":"Alias for context."},
				"context":{"type":"integer","minimum":0,"description":"Lines to show before and after each match."},
				"-n":{"type":"boolean","description":"Show line numbers. Defaults to true."},
				"-i":{"type":"boolean","description":"Case insensitive search."},
				"-o":{"type":"boolean","description":"Print only the matched parts of each line."},
				"type":{"type":"string","description":"File type to search (rg --type), e.g. js, py, rust, go."},
				"head_limit":{"type":"integer","minimum":0,"description":"Limit output to the first N lines/entries. Defaults to 250; 0 means unlimited."},
				"offset":{"type":"integer","minimum":0,"description":"Skip the first N lines/entries."},
				"multiline":{"type":"boolean","description":"Allow patterns to span lines."}
			}
		}`),
		MaxOutput: 20_000,
		Timeout:   30 * time.Second,
	}
}

type grepTool struct{}

func (grepTool) Spec() tool.Spec { return grepSpec() }

func (grepTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	pattern := aliasString(m, "pattern")
	if pattern == "" {
		return tool.Plan{}, errs.Newf(errs.ErrInvalid, "pattern is required")
	}
	root := aliasString(m, "path")
	return tool.Plan{
		Effects:  tool.EffectRead,
		Targets:  []tool.Target{pathTarget(root)},
		Access:   []tool.Access{fsAccess(resolve(env, root), tool.AccessRead)},
		Tracking: tool.Tracking{Level: tool.TrackingNone},
	}, nil
}

type grepFile struct {
	rel     string
	lines   []string
	matches []grepMatch
}

type grepMatch struct {
	line int
	text string
}

func (grepTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	pattern := aliasString(m, "pattern")
	if pattern == "" {
		return tool.ErrorResult("pattern is required"), nil
	}
	flags := ""
	if boolArg(m, "-i", false) {
		flags += "(?i)"
	}
	if boolArg(m, "multiline", false) {
		flags += "(?s)"
	}
	re, err := regexp.Compile(flags + pattern)
	if err != nil {
		return tool.ErrorResult(errs.Newf(errs.ErrInvalid, "invalid pattern: %v", err).Error()), nil
	}
	mode := aliasString(m, "output_mode")
	if mode == "" {
		mode = "files_with_matches"
	}
	if mode != "content" && mode != "files_with_matches" && mode != "count" {
		return tool.ErrorResult("output_mode must be content, files_with_matches or count"), nil
	}
	base := resolve(env, aliasString(m, "path"))
	baseInfo, err := os.Stat(base)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot search %s: %v", base, err)), nil
	}
	globFilter := aliasString(m, "glob")
	typeFilter := aliasString(m, "type")
	multiline := boolArg(m, "multiline", false)

	var files []grepFile
	totalMatches := 0
	scan := func(path string, info os.FileInfo) error {
		if info.Size() > grepMaxFileBytes {
			return nil
		}
		rel := displayRel(path, env.WorkspaceRoot, base)
		searchRel := rel
		if baseInfo.IsDir() {
			if r, err := filepath.Rel(base, path); err == nil {
				searchRel = filepath.ToSlash(r)
			}
		}
		if globFilter != "" && !globPath(globFilter, searchRel) && !globPath(globFilter, filepath.Base(path)) {
			return nil
		}
		if typeFilter != "" && !matchesFileType(filepath.Base(path), typeFilter) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || looksBinary(data) {
			return nil
		}
		text := toLF(string(data))
		file := grepFile{rel: rel, lines: strings.Split(text, "\n")}
		if multiline {
			for _, loc := range re.FindAllStringIndex(text, -1) {
				line := strings.Count(text[:loc[0]], "\n") + 1
				matchText := text[loc[0]:]
				if end := strings.IndexByte(matchText, '\n'); end >= 0 {
					matchText = matchText[:end]
				}
				file.matches = append(file.matches, grepMatch{line: line, text: matchText})
			}
		} else {
			for i, lineText := range file.lines {
				if re.MatchString(lineText) {
					file.matches = append(file.matches, grepMatch{line: i + 1, text: lineText})
				}
			}
		}
		if len(file.matches) > 0 {
			files = append(files, file)
			totalMatches += len(file.matches)
			if totalMatches >= grepScanLimit {
				return filepath.SkipAll
			}
		}
		return nil
	}
	if baseInfo.IsDir() {
		if err := walkWorkspace(base, scan); err != nil {
			return tool.ErrorResult(err.Error()), nil
		}
	} else {
		_ = scan(base, baseInfo)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })

	limit := intArg(m, "head_limit", grepDefaultLimit)
	if limit < 0 {
		limit = grepDefaultLimit
	}
	offset := intArg(m, "offset", 0)
	if offset < 0 {
		offset = 0
	}

	switch mode {
	case "files_with_matches":
		rels := make([]string, 0, len(files))
		for _, file := range files {
			rels = append(rels, file.rel)
		}
		rels = applyWindow(rels, offset, limit)
		if len(rels) == 0 {
			return tool.TextResult("No matches."), nil
		}
		return tool.TextResult(strings.Join(rels, "\n")), nil
	case "count":
		var lines []string
		for _, file := range files {
			lines = append(lines, fmt.Sprintf("%s:%d", file.rel, len(file.matches)))
		}
		lines = applyWindow(lines, offset, limit)
		if len(lines) == 0 {
			return tool.TextResult("No matches."), nil
		}
		return tool.TextResult(strings.Join(lines, "\n")), nil
	}

	before := intArg(m, "-B", intArg(m, "context", intArg(m, "-C", 0)))
	after := intArg(m, "-A", intArg(m, "context", intArg(m, "-C", 0)))
	showNumbers := boolArg(m, "-n", true)
	onlyMatching := boolArg(m, "-o", false)
	var out []string
	for _, file := range files {
		if before == 0 && after == 0 {
			for _, match := range file.matches {
				text := match.text
				if onlyMatching {
					text = strings.Join(re.FindAllString(text, -1), "\n")
				}
				if showNumbers {
					out = append(out, fmt.Sprintf("%s:%d:%s", file.rel, match.line, text))
				} else {
					out = append(out, fmt.Sprintf("%s:%s", file.rel, text))
				}
			}
			continue
		}
		for _, group := range contextGroups(file, before, after) {
			if len(out) > 0 {
				out = append(out, "--")
			}
			out = append(out, group...)
		}
	}
	out = applyWindow(out, offset, limit)
	if len(out) == 0 {
		return tool.TextResult("No matches."), nil
	}
	return tool.TextResult(strings.Join(out, "\n")), nil
}

// contextGroups renders each match with its surrounding lines and merges
// overlapping windows, so a dense region is not repeated.
func contextGroups(file grepFile, before, after int) [][]string {
	if len(file.lines) == 0 {
		return nil
	}
	isMatch := make(map[int]bool, len(file.matches))
	for _, match := range file.matches {
		isMatch[match.line] = true
	}
	type window struct{ lo, hi int }
	var windows []window
	for _, match := range file.matches {
		lo := max(0, match.line-1-before)
		hi := min(len(file.lines), match.line+after)
		if len(windows) > 0 && lo <= windows[len(windows)-1].hi {
			if hi > windows[len(windows)-1].hi {
				windows[len(windows)-1].hi = hi
			}
			continue
		}
		windows = append(windows, window{lo: lo, hi: hi})
	}
	var groups [][]string
	for _, w := range windows {
		var group []string
		for i := w.lo; i < w.hi; i++ {
			separator := "-"
			if isMatch[i+1] {
				separator = ":"
			}
			group = append(group, fmt.Sprintf("%s%s%d%s%s", file.rel, separator, i+1, separator, file.lines[i]))
		}
		groups = append(groups, group)
	}
	return groups
}

func applyWindow(lines []string, offset, limit int) []string {
	if offset >= len(lines) {
		return nil
	}
	lines = lines[offset:]
	if limit > 0 && limit < len(lines) {
		lines = lines[:limit]
	}
	return lines
}

// fileTypeExtensions maps a ripgrep type name to extensions. It is a switch
// rather than package state so the architecture check stays green.
func fileTypeExtensions(typ string) ([]string, bool) {
	switch strings.ToLower(typ) {
	case "go":
		return []string{".go"}, true
	case "js":
		return []string{".js", ".jsx", ".mjs", ".cjs"}, true
	case "ts":
		return []string{".ts", ".tsx", ".mts", ".cts"}, true
	case "py":
		return []string{".py", ".pyi"}, true
	case "rust":
		return []string{".rs"}, true
	case "java":
		return []string{".java"}, true
	case "rb":
		return []string{".rb"}, true
	case "php":
		return []string{".php"}, true
	case "c":
		return []string{".c", ".h"}, true
	case "cpp":
		return []string{".cpp", ".cc", ".cxx", ".hpp", ".hh", ".hxx"}, true
	case "cs":
		return []string{".cs"}, true
	case "sh":
		return []string{".sh", ".bash", ".zsh", ".fish"}, true
	case "json":
		return []string{".json", ".jsonc"}, true
	case "yaml":
		return []string{".yaml", ".yml"}, true
	case "md":
		return []string{".md", ".markdown"}, true
	case "html":
		return []string{".html", ".htm"}, true
	case "css":
		return []string{".css", ".scss", ".less"}, true
	case "sql":
		return []string{".sql"}, true
	case "toml":
		return []string{".toml"}, true
	case "xml":
		return []string{".xml"}, true
	case "swift":
		return []string{".swift"}, true
	case "kotlin":
		return []string{".kt", ".kts"}, true
	case "dart":
		return []string{".dart"}, true
	case "lua":
		return []string{".lua"}, true
	}
	return nil, false
}

func matchesFileType(name, typ string) bool {
	exts, ok := fileTypeExtensions(typ)
	if !ok {
		return true // an unknown type does not silently filter everything out
	}
	ext := strings.ToLower(filepath.Ext(name))
	for _, candidate := range exts {
		if ext == candidate {
			return true
		}
	}
	return false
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
			case ".git", "node_modules", "vendor", ".veylo", ".mygo", "build", "dist", "target", ".next", ".cache":
				if path != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		return fn(path, info)
	})
}

// displayRel renders a path relative to the workspace root when it is inside
// it, otherwise relative to the search base. The model sees the same path it
// would type into Read.
func displayRel(path, workspaceRoot, base string) string {
	for _, root := range []string{workspaceRoot, base} {
		if root == "" {
			continue
		}
		if rel, err := filepath.Rel(root, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(path)
}

// globPath matches a slash-separated relative path against a glob with ** and
// brace alternation.
func globPath(pattern, path string) bool {
	for _, expanded := range expandBraces(strings.TrimPrefix(pattern, "./")) {
		if matchSegments(strings.Split(expanded, "/"), strings.Split(path, "/")) {
			return true
		}
	}
	return false
}

func expandBraces(pattern string) []string {
	open := strings.IndexByte(pattern, '{')
	if open < 0 {
		return []string{pattern}
	}
	close := strings.IndexByte(pattern[open:], '}')
	if close < 0 {
		return []string{pattern}
	}
	close += open
	body := pattern[open+1 : close]
	var out []string
	for _, part := range strings.Split(body, ",") {
		out = append(out, expandBraces(pattern[:open]+part+pattern[close+1:])...)
	}
	return out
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
