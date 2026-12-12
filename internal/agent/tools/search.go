package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"veylo/internal/agent/tool"
	"veylo/internal/agent/tools/ripgrep"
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
	abs, artifact, err := resolveInput(env, root)
	if err != nil {
		return tool.Plan{}, err
	}
	if artifact {
		return tool.Plan{}, errs.Newf(errs.ErrInvalid, "glob searches a directory; %s is a stored file. Use grep to search it.", root)
	}
	return tool.Plan{
		Effects:  tool.EffectRead,
		Targets:  []tool.Target{pathTarget(root)},
		Access:   []tool.Access{fsAccess(abs, tool.AccessRead)},
		Tracking: tool.Tracking{Level: tool.TrackingNone},
	}, nil
}

type globMatch struct {
	rel   string
	mtime time.Time
}

// uselessText is a result that only says nothing matched. Pruning may elide it
// ahead of the recent window: it spent context and taught the model nothing.
func uselessText(text string) tool.Result {
	res := tool.TextResult(text)
	res.Useless = true
	return res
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
		return uselessText("No files found"), nil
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

type grepTool struct {
	// rgDir is the directory the embedded ripgrep binary is installed into on
	// first use. Empty disables ripgrep and keeps the Go implementation.
	rgDir string
}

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
	abs, artifact, err := resolveInput(env, root)
	if err != nil {
		return tool.Plan{}, err
	}
	target := pathTarget(root)
	if artifact {
		// A stored artifact is harness evidence, not a workspace path.
		target = tool.Target{Kind: tool.TargetResource, Value: root}
	}
	return tool.Plan{
		Effects:  tool.EffectRead,
		Targets:  []tool.Target{target},
		Access:   []tool.Access{fsAccess(abs, tool.AccessRead)},
		Tracking: tool.Tracking{Level: tool.TrackingNone},
	}, nil
}

// grepQuery is one grep call after argument normalization. Both engines read
// it, so a call searches the same files the same way whichever matcher runs.
type grepQuery struct {
	pattern      string
	mode         string
	base         string
	baseIsDir    bool
	glob         string
	typ          string
	ignoreCase   bool
	multiline    bool
	onlyMatching bool
	showNumbers  bool
	before       int
	after        int
	limit        int
	offset       int
}

// decodeGrepQuery validates the arguments; the returned string is the message
// the model sees when the call is malformed.
func decodeGrepQuery(env tool.Env, args json.RawMessage) (*grepQuery, string) {
	m, err := decodeArgs(args)
	if err != nil {
		return nil, err.Error()
	}
	pattern := aliasString(m, "pattern")
	if pattern == "" {
		return nil, "pattern is required"
	}
	mode := aliasString(m, "output_mode")
	if mode == "" {
		mode = "files_with_matches"
	}
	if mode != "content" && mode != "files_with_matches" && mode != "count" {
		return nil, "output_mode must be content, files_with_matches or count"
	}
	base, _, err := resolveInput(env, aliasString(m, "path"))
	if err != nil {
		return nil, err.Error()
	}
	info, err := os.Stat(base)
	if err != nil {
		return nil, fmt.Sprintf("Cannot search %s: %v", base, err)
	}
	limit := intArg(m, "head_limit", grepDefaultLimit)
	if limit < 0 {
		limit = grepDefaultLimit
	}
	offset := intArg(m, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	return &grepQuery{
		pattern:      pattern,
		mode:         mode,
		base:         base,
		baseIsDir:    info.IsDir(),
		glob:         aliasString(m, "glob"),
		typ:          aliasString(m, "type"),
		ignoreCase:   boolArg(m, "-i", false),
		multiline:    boolArg(m, "multiline", false),
		onlyMatching: boolArg(m, "-o", false),
		showNumbers:  boolArg(m, "-n", true),
		before:       intArg(m, "-B", intArg(m, "context", intArg(m, "-C", 0))),
		after:        intArg(m, "-A", intArg(m, "context", intArg(m, "-C", 0))),
		limit:        limit,
		offset:       offset,
	}, ""
}

func (g grepTool) Run(ctx context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	q, problem := decodeGrepQuery(env, call.Args)
	if problem != "" {
		return tool.ErrorResult(problem), nil
	}
	// A build that carries ripgrep runs it. Failing to start it falls back to
	// the Go engine rather than failing the search, so a blocked or missing
	// binary never costs a turn.
	if g.rgDir != "" && ripgrep.Available() {
		if bin, err := ripgrep.Path(g.rgDir); err == nil {
			if res, ran, err := runRipgrep(ctx, env, q, bin); ran {
				return res, err
			}
		}
	}
	return runGoGrep(env, q)
}

// runRipgrep runs the bundled rg. ran is false only when the process could not
// start, which is the one case the caller retries with the Go engine.
func runRipgrep(ctx context.Context, env tool.Env, q *grepQuery, bin string) (result tool.Result, ran bool, err error) {
	dir := q.base
	target := "."
	if !q.baseIsDir {
		dir = filepath.Dir(q.base)
		target = filepath.Base(q.base)
	}
	args := []string{
		"--no-config", "--hidden", "--color=never", "--no-heading",
		"--with-filename", "--max-columns", "500",
	}
	for _, name := range []string{".git", ".svn", ".hg", ".bzr", ".jj", ".sl"} {
		args = append(args, "--glob", "!"+name, "--glob", "!**/"+name+"/**")
	}
	if q.multiline {
		args = append(args, "-U", "--multiline-dotall")
	}
	if q.ignoreCase {
		args = append(args, "-i")
	}
	switch q.mode {
	case "content":
		args = append(args, "--json")
		if q.onlyMatching {
			args = append(args, "--only-matching")
		}
		if q.before > 0 {
			args = append(args, "-B", strconv.Itoa(q.before))
		}
		if q.after > 0 {
			args = append(args, "-A", strconv.Itoa(q.after))
		}
	case "files_with_matches":
		args = append(args, "--files-with-matches")
	case "count":
		args = append(args, "-c")
	}
	for _, pattern := range splitGlobPatterns(q.glob) {
		args = append(args, "--glob", pattern)
	}
	for _, pattern := range typeGlobPatterns(q.typ) {
		args = append(args, "--glob", pattern)
	}
	args = append(args, "-e", q.pattern, "--", target)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin, args...)
	cmd.Dir = dir
	configureProcess(cmd) // no console window from a GUI app
	var stderr limitedWriter
	stderr.max = 8 << 10
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		if ctx.Err() != nil {
			return tool.Result{}, true, ctx.Err()
		}
		return tool.Result{}, false, nil
	}
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return tool.Result{}, true, ctx.Err()
		}
		return tool.Result{}, false, nil
	}

	var (
		files   []*rgFile
		paths   []string
		counts  []string
		scanHit bool
		scanErr error
	)
	switch q.mode {
	case "content":
		files, scanHit, scanErr = parseRgContent(stdout, env, q, dir)
	case "files_with_matches":
		paths, scanHit, scanErr = scanRgPaths(stdout, env, q, dir)
	case "count":
		counts, scanHit, scanErr = scanRgCounts(stdout, env, q, dir)
	}
	if scanHit {
		// Stop rg instead of letting it walk a tree whose output is already
		// beyond what head_limit can show.
		cancel()
	}
	werr := cmd.Wait()
	// A cancelled or timed-out run closes the pipe under the scanner; report
	// the context error so the executor maps it to Cancelled/Timed out.
	if ctx.Err() != nil && !scanHit {
		return tool.Result{}, true, ctx.Err()
	}
	if scanErr != nil && !scanHit {
		return tool.ErrorResult("rg: " + scanErr.Error()), true, nil
	}
	if werr != nil && !scanHit {
		var exit *exec.ExitError
		if errors.As(werr, &exit) && exit.ExitCode() == 1 {
			return uselessText("No matches."), true, nil
		}
		msg := strings.TrimSpace(stderr.String())
		if strings.Contains(msg, "regex parse error") {
			return tool.ErrorResult(errs.Newf(errs.ErrInvalid, "invalid pattern: %v", msg).Error()), true, nil
		}
		if msg == "" {
			msg = werr.Error()
		}
		return tool.ErrorResult("rg: " + msg), true, nil
	}

	switch q.mode {
	case "files_with_matches":
		lines := applyWindow(paths, q.offset, q.limit)
		if len(lines) == 0 {
			return uselessText("No matches."), true, nil
		}
		return tool.TextResult(strings.Join(lines, "\n")), true, nil
	case "count":
		lines := applyWindow(counts, q.offset, q.limit)
		if len(lines) == 0 {
			return uselessText("No matches."), true, nil
		}
		return tool.TextResult(strings.Join(lines, "\n")), true, nil
	}
	out := applyWindow(renderRgContent(files, q), q.offset, q.limit)
	if len(out) == 0 {
		return uselessText("No matches."), true, nil
	}
	return tool.TextResult(strings.Join(out, "\n")), true, nil
}

// rgEvent is the subset of ripgrep's JSON event stream the tool reads: one
// match or context line, with every match span on it.
type rgEvent struct {
	Type string `json:"type"`
	Data *struct {
		Path       rgField `json:"path"`
		Lines      rgField `json:"lines"`
		LineNumber int     `json:"line_number"`
		Submatches []struct {
			Match rgField `json:"match"`
		} `json:"submatches"`
	} `json:"data"`
}

// rgField is ripgrep's text-or-bytes pair: text is empty when the bytes are
// not valid UTF-8, in which case the bytes are base64.
type rgField struct {
	Text  string `json:"text"`
	Bytes string `json:"bytes"`
}

func (f rgField) String() string {
	if f.Text != "" || f.Bytes == "" {
		return f.Text
	}
	data, err := base64.StdEncoding.DecodeString(f.Bytes)
	if err != nil {
		return ""
	}
	return string(data)
}

// rgLine is one rendered line of a file, in output order.
type rgLine struct {
	line  int
	text  string
	match bool
}

// rgFile is one file's lines; the path is already display-relative.
type rgFile struct {
	rel   string
	lines []rgLine
}

// parseRgContent turns rg --json into files of lines. A match that spans lines
// becomes one entry per line, with the numbers incrementing, because the tool
// output format is one line per result.
func parseRgContent(r io.Reader, env tool.Env, q *grepQuery, root string) ([]*rgFile, bool, error) {
	sc := newRgScanner(r)
	byRel := map[string]*rgFile{}
	var order []*rgFile
	matches := 0
	for sc.Scan() {
		if matches >= grepScanLimit {
			return order, true, nil
		}
		var event rgEvent
		if err := json.Unmarshal(sc.Bytes(), &event); err != nil {
			continue
		}
		if event.Data == nil || (event.Type != "match" && event.Type != "context") {
			continue
		}
		raw := rgRel(event.Data.Path.String())
		if raw == "" {
			continue
		}
		file := byRel[raw]
		if file == nil {
			file = &rgFile{rel: displayRel(filepath.Join(root, filepath.FromSlash(raw)), env.WorkspaceRoot, q.base)}
			byRel[raw] = file
			order = append(order, file)
		}
		start := event.Data.LineNumber
		if event.Type == "match" {
			if q.onlyMatching {
				if len(event.Data.Submatches) == 0 {
					file.lines = append(file.lines, rgLine{line: start, match: true})
					matches++
					continue
				}
				for _, sub := range event.Data.Submatches {
					for i, part := range rgLines(sub.Match.String()) {
						file.lines = append(file.lines, rgLine{line: start + i, text: part, match: true})
						matches++
					}
				}
				continue
			}
			for i, part := range rgLines(event.Data.Lines.String()) {
				file.lines = append(file.lines, rgLine{line: start + i, text: part, match: true})
				matches++
			}
			continue
		}
		for i, part := range rgLines(event.Data.Lines.String()) {
			file.lines = append(file.lines, rgLine{line: start + i, text: part})
		}
		if matches >= grepScanLimit {
			return order, true, nil
		}
	}
	return order, false, sc.Err()
}

// scanRgPaths reads the --files-with-matches output.
func scanRgPaths(r io.Reader, env tool.Env, q *grepQuery, root string) ([]string, bool, error) {
	sc := newRgScanner(r)
	var out []string
	for sc.Scan() {
		raw := rgRel(sc.Text())
		if raw == "" {
			continue
		}
		out = append(out, displayRel(filepath.Join(root, filepath.FromSlash(raw)), env.WorkspaceRoot, q.base))
		if len(out) >= grepScanLimit {
			sort.Strings(out)
			return out, true, nil
		}
	}
	sort.Strings(out)
	return out, false, sc.Err()
}

// scanRgCounts reads the -c output, splitting at the last colon so paths with
// spaces or drive letters keep their separator intact.
func scanRgCounts(r io.Reader, env tool.Env, q *grepQuery, root string) ([]string, bool, error) {
	sc := newRgScanner(r)
	var out []string
	for sc.Scan() {
		line := sc.Text()
		sep := strings.LastIndexByte(line, ':')
		if sep <= 0 {
			// Searching one explicit file makes rg print the count alone.
			if q.baseIsDir || !isCount(line) {
				continue
			}
			out = append(out, displayRel(q.base, env.WorkspaceRoot, q.base)+":"+line)
			if len(out) >= grepScanLimit {
				sort.Strings(out)
				return out, true, nil
			}
			continue
		}
		raw := rgRel(line[:sep])
		if raw == "" {
			continue
		}
		rel := displayRel(filepath.Join(root, filepath.FromSlash(raw)), env.WorkspaceRoot, q.base)
		out = append(out, rel+line[sep:])
		if len(out) >= grepScanLimit {
			sort.Strings(out)
			return out, true, nil
		}
	}
	sort.Strings(out)
	return out, false, sc.Err()
}

// isCount reports whether s is a positive integer, the shape of rg's per-file
// count in -c output.
func isCount(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0
}

// renderRgContent formats parsed events the way the Go engine does: matches
// with ":", context lines with "-", and "--" between non-adjacent blocks. Files
// are sorted so parallel traversal does not reorder the output.
func renderRgContent(files []*rgFile, q *grepQuery) []string {
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	withContext := q.before > 0 || q.after > 0
	var out []string
	for _, file := range files {
		prev := 0
		for _, line := range file.lines {
			if withContext {
				if len(out) > 0 && line.line != prev+1 {
					out = append(out, "--")
				}
				separator := "-"
				if line.match {
					separator = ":"
				}
				out = append(out, fmt.Sprintf("%s%s%d%s%s", file.rel, separator, line.line, separator, line.text))
			} else {
				if !line.match {
					continue
				}
				if q.showNumbers {
					out = append(out, fmt.Sprintf("%s:%d:%s", file.rel, line.line, line.text))
				} else {
					out = append(out, fmt.Sprintf("%s:%s", file.rel, line.text))
				}
			}
			prev = line.line
		}
	}
	return out
}

// rgRel normalizes a path rg printed relative to the search root.
func rgRel(path string) string {
	if path == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ReplaceAll(path, "\\", "/"), "./")
}

// rgLines splits one rg line field into the lines the tool prints.
func rgLines(text string) []string {
	return strings.Split(strings.TrimSuffix(toLF(text), "\n"), "\n")
}

// splitGlobPatterns splits a user glob into the patterns rg accepts, keeping
// brace alternation intact while allowing space or comma separated lists.
func splitGlobPatterns(glob string) []string {
	var out []string
	for _, field := range strings.Fields(glob) {
		if strings.Contains(field, "{") && strings.Contains(field, "}") {
			out = append(out, field)
			continue
		}
		for _, part := range strings.Split(field, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

// typeGlobPatterns maps a ripgrep type name to the globs rg filters by. The
// mapping lives here so an unknown type stays a no-op instead of an rg error.
func typeGlobPatterns(typ string) []string {
	exts, ok := fileTypeExtensions(typ)
	if !ok {
		return nil
	}
	patterns := make([]string, 0, 2*len(exts))
	for _, ext := range exts {
		patterns = append(patterns, "*"+ext, "**/*"+ext)
	}
	return patterns
}

func newRgScanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	return sc
}

// limitedWriter keeps the head of a stream; rg's stderr is only used for the
// error message, so the tail past the limit never matters.
type limitedWriter struct {
	buf bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); room > 0 {
		if len(p) > room {
			w.buf.Write(p[:room])
		} else {
			w.buf.Write(p)
		}
	}
	return len(p), nil
}

func (w *limitedWriter) String() string { return w.buf.String() }

// runGoGrep is the matcher for builds without a bundled ripgrep. It walks the
// tree itself and applies the same modes and windows as the rg path.
func runGoGrep(env tool.Env, q *grepQuery) (tool.Result, error) {
	flags := ""
	if q.ignoreCase {
		flags += "(?i)"
	}
	if q.multiline {
		flags += "(?s)"
	}
	re, err := regexp.Compile(flags + q.pattern)
	if err != nil {
		return tool.ErrorResult(errs.Newf(errs.ErrInvalid, "invalid pattern: %v", err).Error()), nil
	}

	var files []grepFile
	totalMatches := 0
	scan := func(path string, info os.FileInfo) error {
		if info.Size() > grepMaxFileBytes {
			return nil
		}
		rel := displayRel(path, env.WorkspaceRoot, q.base)
		searchRel := rel
		if q.baseIsDir {
			if r, err := filepath.Rel(q.base, path); err == nil {
				searchRel = filepath.ToSlash(r)
			}
		}
		if q.glob != "" && !globPath(q.glob, searchRel) && !globPath(q.glob, filepath.Base(path)) {
			return nil
		}
		if q.typ != "" && !matchesFileType(filepath.Base(path), q.typ) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || looksBinary(data) {
			return nil
		}
		text := toLF(string(data))
		file := grepFile{rel: rel, lines: strings.Split(text, "\n")}
		if q.multiline {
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
	if q.baseIsDir {
		if err := walkWorkspace(q.base, scan); err != nil {
			return tool.ErrorResult(err.Error()), nil
		}
	} else if info, err := os.Stat(q.base); err == nil {
		_ = scan(q.base, info)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })

	switch q.mode {
	case "files_with_matches":
		rels := make([]string, 0, len(files))
		for _, file := range files {
			rels = append(rels, file.rel)
		}
		rels = applyWindow(rels, q.offset, q.limit)
		if len(rels) == 0 {
			return uselessText("No matches."), nil
		}
		return tool.TextResult(strings.Join(rels, "\n")), nil
	case "count":
		var lines []string
		for _, file := range files {
			lines = append(lines, fmt.Sprintf("%s:%d", file.rel, len(file.matches)))
		}
		lines = applyWindow(lines, q.offset, q.limit)
		if len(lines) == 0 {
			return uselessText("No matches."), nil
		}
		return tool.TextResult(strings.Join(lines, "\n")), nil
	}

	var out []string
	for _, file := range files {
		if q.before == 0 && q.after == 0 {
			for _, match := range file.matches {
				text := match.text
				if q.onlyMatching {
					text = strings.Join(re.FindAllString(text, -1), "\n")
				}
				if q.showNumbers {
					out = append(out, fmt.Sprintf("%s:%d:%s", file.rel, match.line, text))
				} else {
					out = append(out, fmt.Sprintf("%s:%s", file.rel, text))
				}
			}
			continue
		}
		for _, group := range contextGroups(file, q.before, q.after) {
			if len(out) > 0 {
				out = append(out, "--")
			}
			out = append(out, group...)
		}
	}
	out = applyWindow(out, q.offset, q.limit)
	if len(out) == 0 {
		return uselessText("No matches."), nil
	}
	return tool.TextResult(strings.Join(out, "\n")), nil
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
