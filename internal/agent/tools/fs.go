// Package tools holds the built-in tools. Every tool declares a plan before it
// runs: effects, structured targets, access keys and tracking level. Tools
// never check permissions themselves; the executor's policy layer does that.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/policy/shellparse"
	"veylo/internal/agent/tool"
)

// Options carries the optional ports a builtin needs. The composition root
// supplies the resident PowerShell parser; a zero Options keeps the pure
// tokenizer fallback.
type Options struct {
	PowerShell shellparse.PowerShellParser
	// AllowPrivateHosts permits WebFetch to reach loopback and private
	// addresses. Production leaves it false; tests that run an httptest
	// server set it true.
	AllowPrivateHosts bool
	// RgBinDir is where the embedded ripgrep binary is installed on first
	// use. Empty keeps Grep on the Go implementation (tests, platforms
	// without a vendored build).
	RgBinDir string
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

func Builtins() []tool.Tool { return BuiltinsWith(Options{}) }

// BuiltinsWith returns the builtins configured with the given ports.
func BuiltinsWith(o Options) []tool.Tool { return builtins(o) }

func builtins(o Options) []tool.Tool {
	return []tool.Tool{
		readTool{}, writeTool{}, editTool{}, applyPatchTool{},
		shellTool{ps: o.PowerShell}, globTool{}, grepTool{rgDir: o.RgBinDir},
		fetchTool{allowPrivate: o.AllowPrivateHosts, cache: &sync.Map{}}, webSearchTool{allowPrivate: o.AllowPrivateHosts}, skillTool{}, memoryTool{}, taskTool{},
		taskOutputTool{}, taskStopTool{}, askTool{}, planTool{}, enterPlanTool{},
		exitPlanTool{}, todoTool{}, todoReadTool{}, toolSearchTool{},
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

// aliasString returns the first non-empty string among aliases. The ZCode
// model-facing names come first; legacy names stay accepted so a conversation
// recorded before the rename still replays.
func aliasString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := m[key].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func intArg(m map[string]any, key string, def int) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		var n int
		if _, err := fmt.Sscanf(strings.TrimSpace(v), "%d", &n); err == nil {
			return n
		}
	}
	return def
}

func boolArg(m map[string]any, key string, def bool) bool {
	switch v := m[key].(type) {
	case bool:
		return v
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "1", "yes", "y", "on":
			return true
		case "false", "0", "no", "n", "off":
			return false
		}
	}
	return def
}

func pathTarget(path string) tool.Target {
	return tool.Target{Kind: tool.TargetPath, Value: path}
}

// refuseArtifact rejects writes to stored evidence. A local:// reference names
// output the harness produced, not a workspace file, so editing it would either
// fail or write into the data directory.
func refuseArtifact(path string) error {
	if !strings.HasPrefix(path, core.ArtifactScheme) {
		return nil
	}
	return fmt.Errorf("%s is stored tool output: read-only evidence, edit the source file instead", path)
}

// resolveInput resolves a tool path argument. artifact reports a harness
// reference (local://N): its backing file is immutable evidence under the data
// directory, so a read skips the read-state cache and edit refuses it.
func resolveInput(env tool.Env, path string) (abs string, artifact bool, err error) {
	if !strings.HasPrefix(path, core.ArtifactScheme) {
		return resolve(env, path), false, nil
	}
	if env.Artifacts == nil {
		return "", true, fmt.Errorf("unknown artifact %s: this session has no artifact store", path)
	}
	abs, ok := env.Artifacts.Locate(env.Session, path)
	if !ok {
		return "", true, fmt.Errorf("unknown artifact %s: it was not stored for this session, or it has expired; read the tool result that named it again", path)
	}
	return abs, true, nil
}

func fsAccess(path string, mode tool.AccessMode) tool.Access {
	return tool.Access{Key: "fs:" + filepath.ToSlash(filepath.Clean(path)), Mode: mode}
}

func readStateOf(env tool.Env) *tool.ReadState {
	if rs, ok := env.ReadStates.(*tool.ReadState); ok {
		return rs
	}
	return nil
}

// ---------------------------------------------------------------- Read

const readUnchangedStub = "Wasted call — file unchanged since your last Read. Refer to that earlier tool_result instead."

func readSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"anyOf":[{"required":["file_path"]},{"required":["path"]}],
		"properties":{
			"file_path":{"type":"string","description":"The absolute path to the file to read, or a local://N reference to output the harness stored for this session"},
			"path":{"type":"string","description":"Alias for file_path"},
			"offset":{"type":"integer","minimum":0,"description":"The line number to start reading from. Only provide if the file is too large to read at once."},
			"limit":{"type":"integer","minimum":1,"description":"The number of lines to read. Only provide if the file is too large to read at once."}
		}
	}`)
}

func readToolSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/read", Title: "Read file", MaxEffects: tool.EffectRead, Untrusted: true,
		Description: "Reads a file from the local filesystem.\n\n" +
			"- `file_path` must be an absolute path.\n" +
			"- Reads up to 2000 lines by default.\n" +
			"- A `local://N` path reads output the harness stored for this session, so a truncated result stays available without re-running the command.\n" +
			"- When you already know which part of the file you need, only read that part. This can be important for larger files.\n" +
			"- Results are returned using cat -n format, with line numbers starting at 1.\n" +
			"- Reading a directory, a missing file, or an empty file returns an error or system reminder rather than content.\n" +
			"- Do NOT re-read a file you just edited to verify — Edit/Write would have errored if the change failed, and the harness tracks file state for you.",
		Schema: readSchema(), MaxOutput: readMaxOutputBytes,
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
	path := aliasString(m, "file_path", "path")
	if path == "" {
		return tool.Plan{}, errors.New("file_path is required")
	}
	abs, artifact, err := resolveInput(env, path)
	if err != nil {
		return tool.Plan{}, err
	}
	target := pathTarget(path)
	if artifact {
		// Stored output is evidence the harness wrote, not a workspace file: its
		// reference is a resource, so the workspace-boundary rule does not apply.
		target = tool.Target{Kind: tool.TargetResource, Value: path}
	}
	return tool.Plan{
		Effects:  tool.EffectRead,
		Targets:  []tool.Target{target},
		Access:   []tool.Access{fsAccess(abs, tool.AccessRead)},
		Tracking: tool.Tracking{Level: tool.TrackingNone},
	}, nil
}

func (readTool) Run(ctx context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	path := aliasString(m, "file_path", "path")
	abs, artifact, err := resolveInput(env, path)
	if err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	if mime := imageMIME(abs); mime != "" {
		return readImage(ctx, env, path, abs, mime)
	}
	if strings.EqualFold(filepath.Ext(abs), ".pdf") {
		return readPDF(ctx, env, path, abs)
	}
	if err := validateReadablePath(abs); err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			message := fmt.Sprintf("File does not exist. Note: your current working directory is %s.", env.WorkspaceRoot)
			if suggestion := suggestSimilarFile(abs); suggestion != "" {
				message += " Did you mean " + suggestion + "?"
			}
			return tool.ErrorResult(message), nil
		}
		return tool.ErrorResult(fmt.Sprintf("Cannot read %s: %v", path, err)), nil
	}
	if info.IsDir() {
		return tool.ErrorResult(fmt.Sprintf("%s is a directory. Use Glob or Bash to list it, or read a file inside it.", path)), nil
	}

	offset := intArg(m, "offset", 1)
	if offset < 1 {
		offset = 1
	}
	_, limitGiven := m["limit"]
	limit := intArg(m, "limit", readDefaultMaxLines)
	if limit <= 0 {
		limit = readDefaultMaxLines
	}

	state := readStateOf(env)
	// Stored output has no file identity to compare against and is never an
	// edit target, so it bypasses the read-state table entirely.
	if state != nil && !artifact {
		if entry, ok := state.Entry(abs); ok && entry.Source == "read" && !entry.Partial &&
			entry.Offset == offset && entry.Limit == limit &&
			entry.Size == info.Size() && entry.ModTime.UnixNano() == info.ModTime().UnixNano() {
			return tool.TextResult(readUnchangedStub), nil
		}
	}

	if info.Size() > 64<<20 {
		return tool.ErrorResult(fmt.Sprintf("File is too large to read safely (%s). Read a range with offset and limit.", formatSize(info.Size()))), nil
	}
	file, err := ReadTextFile(abs)
	if err != nil {
		if errors.Is(err, ErrBinaryFile) {
			return tool.ErrorResult("This tool cannot read binary files, or the file is not valid UTF-8/GB18030 text. Use a skill or a shell command that can read the format."), nil
		}
		return tool.ErrorResult(fmt.Sprintf("Cannot read %s: %v", path, err)), nil
	}
	rawHash := ""
	if !artifact {
		if raw, err := os.ReadFile(abs); err == nil {
			rawHash = tool.HashBytes(raw)
		}
	}
	if file.Size == 0 {
		if state != nil && !artifact {
			state.Remember(abs, tool.ReadEntry{
				Hash: rawHash, Offset: offset, Limit: limit, Size: 0,
				ModTime: info.ModTime(), Source: "read", Mode: file.Mode,
			})
		}
		return tool.TextResult("<system-reminder>Warning: the file exists but the contents are empty.</system-reminder>"), nil
	}

	// A whole-file read of an oversized file is answered with the head of the
	// file plus an explicit notice, which is more useful than an error.
	notice := ""
	if !limitGiven && offset == 1 && file.Size > readMaxFileBytes {
		notice = fmt.Sprintf("[Truncated: PARTIAL view — file is %s; showing the first %d lines. Read a range with offset and limit to see more.]",
			formatSize(file.Size), limit)
	}
	window, start, total := readLineWindow(file.Text, offset, limit)
	if start > total && total > 0 {
		return tool.TextResult(fmt.Sprintf("<system-reminder>Warning: the file exists but is shorter than the provided offset (%d). The file has %d lines.</system-reminder>", offset, total)), nil
	}
	formatted := numberedLines(window, start)
	// Enforce the token budget by shrinking the window rather than returning
	// an unbounded result. ZCode shrinks to 85% and then 70% of the fit.
	partial := start+len(window)-1 < total
	if estimateTokens(formatted) > readMaxOutputTokens {
		partial = true
		fit := len(window) * 85 / 100
		for attempt := 0; attempt < 6 && fit > 0 && estimateTokens(numberedLines(window[:fit], start)) > readMaxOutputTokens; attempt++ {
			fit = fit * 7 / 10
		}
		if fit <= 0 {
			return tool.ErrorResult("The requested read exceeds the output token budget. Read a smaller range with offset and limit."), nil
		}
		window = window[:fit]
		formatted = numberedLines(window, start)
		notice = fmt.Sprintf("[Truncated: PARTIAL view — showing %d lines from line %d; the result exceeds the output token budget. Read a smaller range to see more.]", len(window), start)
	}
	if notice != "" {
		formatted = "<system-reminder>" + notice + "</system-reminder>\n" + formatted
	}
	if state != nil && !artifact {
		state.Remember(abs, tool.ReadEntry{
			Content: splitJoin(window), Hash: rawHash,
			Offset: offset, Limit: limit, Size: info.Size(), ModTime: info.ModTime(),
			Source: "read", Mode: file.Mode, Partial: partial,
		})
	}
	display, _ := json.Marshal(map[string]any{
		"kind": displayKind(artifact), "path": path, "startLine": start,
		"endLine": start + len(window) - 1, "totalLines": total,
		// These fields hydrate read-before-edit on resume. Milliseconds,
		// not nanoseconds: a JSON number loses precision above 2^53.
		"hash": rawHash, "size": info.Size(),
		"mtimeMs": info.ModTime().UnixMilli(), "offset": offset,
		"limit": limit, "partial": partial,
	})
	return tool.Result{Content: []core.Part{{Kind: core.PartText, Text: formatted}}, Display: display}, nil
}

// displayKind tells the timeline how to label a read: stored evidence is not a
// workspace file, so a card must not offer to open it as one.
func displayKind(artifact bool) string {
	if artifact {
		return "artifact"
	}
	return "read"
}

func splitJoin(lines []string) string { return strings.Join(lines, "\n") }

// imageMIME maps the image extensions a provider can accept.
func imageMIME(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return ""
}

// readPDF attaches a PDF as a document part. Providers that understand PDFs
// (Anthropic today) see the pages; others render a text placeholder.
func readPDF(ctx context.Context, env tool.Env, path, abs string) (tool.Result, error) {
	info, err := os.Stat(abs)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot read %s: %v", path, err)), nil
	}
	if info.Size() > 10<<20 {
		return tool.ErrorResult(fmt.Sprintf("PDF is %s; the inline limit is 10 MB.", formatSize(info.Size()))), nil
	}
	if env.Blobs == nil {
		return tool.ErrorResult("PDF reading is not available in this session (no blob store)."), nil
	}
	file, err := os.Open(abs)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot read %s: %v", path, err)), nil
	}
	defer file.Close()
	ref, err := env.Blobs.Put(ctx, file)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot store the PDF: %v", err)), nil
	}
	if refs, ok := env.Blobs.(interface {
		Ref(ctx context.Context, hash, owner string) error
	}); ok {
		_ = refs.Ref(ctx, ref.Hash, string(env.Session))
	}
	text := fmt.Sprintf("Read PDF: %s (application/pdf, %s)", path, formatSize(info.Size()))
	return tool.Result{Content: []core.Part{
		{Kind: core.PartText, Text: text},
		{Kind: core.PartFile, BlobHash: ref.Hash, MIME: "application/pdf", Name: filepath.Base(abs)},
	}}, nil
}

// readImage stores the file in the blob store and returns an image part. The
// bytes never enter the event log; the part carries the content hash and the
// provider adapter loads them through llm.Request.Media.
func readImage(ctx context.Context, env tool.Env, path, abs, mime string) (tool.Result, error) {
	info, err := os.Stat(abs)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot read %s: %v", path, err)), nil
	}
	if info.Size() > 5<<20 {
		return tool.ErrorResult(fmt.Sprintf("Image is %s; the inline limit is 5 MB. Resize it first or use a shell tool to inspect it.", formatSize(info.Size()))), nil
	}
	if env.Blobs == nil {
		return tool.ErrorResult("Image reading is not available in this session (no blob store)."), nil
	}
	file, err := os.Open(abs)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot read %s: %v", path, err)), nil
	}
	defer file.Close()
	ref, err := env.Blobs.Put(ctx, file)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot store the image: %v", err)), nil
	}
	if refs, ok := env.Blobs.(interface {
		Ref(ctx context.Context, hash, owner string) error
	}); ok {
		_ = refs.Ref(ctx, ref.Hash, string(env.Session))
	}
	text := fmt.Sprintf("Read image: %s (%s, %s)", path, mime, formatSize(info.Size()))
	return tool.Result{Content: []core.Part{
		{Kind: core.PartText, Text: text},
		{Kind: core.PartImage, BlobHash: ref.Hash, MIME: mime, Name: filepath.Base(abs)},
	}}, nil
}

// --------------------------------------------------------------- Write

func writeSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"anyOf":[{"required":["file_path","content"]},{"required":["path","content"]}],
		"properties":{
			"file_path":{"type":"string","description":"The absolute path to the file to write"},
			"path":{"type":"string","description":"Alias for file_path"},
			"content":{"type":"string","description":"The complete content to write"}
		}
	}`)
}

func writeSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/write", Title: "Write file", MaxEffects: tool.EffectWrite,
		Description: "Writes a file to the local filesystem, overwriting if one exists.\n\n" +
			"When to use: creating a new file, or fully replacing one you've already Read. Overwriting an existing file you haven't Read will fail. For partial changes, use Edit instead.",
		Schema: writeSchema(), MaxOutput: 16 << 10,
		Timeout: 30 * time.Second,
	}
}

type writeTool struct{}

func (writeTool) Spec() tool.Spec { return writeSpec() }

func (writeTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	path := aliasString(m, "file_path", "path")
	if path == "" {
		return tool.Plan{}, errors.New("file_path is required")
	}
	if err := refuseArtifact(path); err != nil {
		return tool.Plan{}, err
	}
	content := stringArg(m, "content")
	if len(content) > writeMaxFileBytes {
		return tool.Plan{}, errors.New("content is too large to write")
	}
	return tool.Plan{
		Effects:  tool.EffectWrite,
		Targets:  []tool.Target{pathTarget(path)},
		Access:   []tool.Access{fsAccess(resolve(env, path), tool.AccessWrite)},
		Tracking: tool.Tracking{Level: tool.TrackingExact, Paths: []string{path}},
	}, nil
}

func (writeTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	path := aliasString(m, "file_path", "path")
	content := stringArg(m, "content")
	abs := resolve(env, path)
	state := readStateOf(env)

	var (
		oldText    string
		encoding               = EncodingUTF8
		lineEnding             = "\n"
		mode       os.FileMode = 0o644
		existed    bool
	)
	if existing, err := os.Stat(abs); err == nil {
		existed = true
		if existing.IsDir() {
			return tool.ErrorResult(fmt.Sprintf("%s is a directory; cannot write a file over it.", path)), nil
		}
		if existing.Size() > writeMaxFileBytes {
			return tool.ErrorResult(fmt.Sprintf("File is too large to write safely (%s).", formatSize(existing.Size()))), nil
		}
		if state != nil {
			if issue := readStateIssue(state, abs, existing); issue != "" {
				return tool.ErrorResult(issue), nil
			}
		}
		file, err := ReadTextFile(abs)
		if err != nil {
			return tool.ErrorResult(fmt.Sprintf("Cannot read %s before overwriting it: %v", path, err)), nil
		}
		// Even when read-state is not wired (tests), preserve the file's
		// encoding and line endings instead of silently rewriting them.
		oldText, encoding, lineEnding, mode = file.Text, file.Encoding, file.LineEnding, file.Mode
	} else if !errors.Is(err, os.ErrNotExist) {
		return tool.ErrorResult(fmt.Sprintf("Cannot inspect %s: %v", path, err)), nil
	}

	data, err := EncodeText(content, encoding, lineEnding)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot encode the content: %v", err)), nil
	}
	if err := AtomicWrite(abs, data, mode); err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot write %s: %v", path, err)), nil
	}
	if state != nil {
		if st, err := os.Stat(abs); err == nil {
			state.Remember(abs, tool.ReadEntry{
				Content: content, Hash: tool.HashBytes(data), Offset: 1, Limit: 0,
				Size: st.Size(), ModTime: st.ModTime(), Source: "write", Mode: mode,
			})
		}
	}
	if !existed {
		return tool.TextResult("File created successfully at: " + path + " (file state is current in your context — no need to Read it back)"), nil
	}
	result := tool.TextResult(fmt.Sprintf("The file %s has been updated successfully. (file state is current in your context — no need to Read it back)", path))
	result.Display = diffDisplay(path, toLF(oldText), toLF(content))
	return result, nil
}

// readStateIssue returns the model-visible reason an edit may not proceed, or
// "" when the model has a current full view. The two cases are separate on
// purpose: "read it first" asks for a read, while "modified since" tells the
// model its context is stale.
func readStateIssue(state *tool.ReadState, abs string, info os.FileInfo) string {
	entry, ok := state.Entry(abs)
	if !ok || entry.Source == "" {
		return "File has not been read yet. Read it first before writing to it."
	}
	if entry.Partial {
		return "File has not been fully read. The earlier read was partial; read the whole file before writing to it."
	}
	// Compare mtime at millisecond precision: a Read display persisted for
	// resume only carries UnixMilli, and the digest below is the authority for
	// content anyway. Nanosecond equality would reject every hydrated entry on
	// filesystems whose mtime is not millisecond-aligned.
	if entry.Size != info.Size() || entry.ModTime.UnixMilli() != info.ModTime().UnixMilli() {
		return "File has been modified since read, either by the user or by a linter. Read it again before attempting to write it."
	}
	// mtime can be preserved by a tool that rewrites a file; the digest is the
	// authority when it is known.
	if entry.Hash != "" {
		if data, err := os.ReadFile(abs); err == nil && tool.HashBytes(data) != entry.Hash {
			return "File has been modified since read, either by the user or by a linter. Read it again before attempting to write it."
		}
	}
	return ""
}

// ---------------------------------------------------------------- Edit

func editSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"anyOf":[
			{"required":["file_path","old_string","new_string"]},
			{"required":["path","oldText","newText"]}
		],
		"properties":{
			"file_path":{"type":"string","description":"The absolute path to the file to edit"},
			"path":{"type":"string","description":"Alias for file_path"},
			"old_string":{"type":"string","description":"The exact text to replace"},
			"new_string":{"type":"string","description":"The replacement text"},
			"oldText":{"type":"string","description":"Alias for old_string"},
			"newText":{"type":"string","description":"Alias for new_string"},
			"replace_all":{"type":"boolean","description":"Replace every occurrence instead of requiring a unique match"}
		}
	}`)
}

func editSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/edit", Title: "Edit file", MaxEffects: tool.EffectWrite,
		Description: "Performs exact string replacement in a file.\n\n" +
			"- You must Read the file in this conversation before editing, or the call will fail.\n" +
			"- `old_string` must match the file exactly, including indentation, and be unique — the edit fails otherwise. Strip the Read line prefix (line number + tab) before matching.\n" +
			"- `replace_all: true` replaces every occurrence instead.",
		Schema: editSchema(), MaxOutput: 16 << 10,
		Timeout: 30 * time.Second,
	}
}

type editTool struct{}

func (editTool) Spec() tool.Spec { return editSpec() }

func (editTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	path := aliasString(m, "file_path", "path")
	if path == "" {
		return tool.Plan{}, errors.New("file_path is required")
	}
	if err := refuseArtifact(path); err != nil {
		return tool.Plan{}, err
	}
	oldText := aliasString(m, "old_string", "oldText")
	newText := aliasString(m, "new_string", "newText")
	preview, _ := json.Marshal(map[string]string{"old": oldText, "new": newText})
	return tool.Plan{
		Effects:  tool.EffectWrite,
		Targets:  []tool.Target{pathTarget(path)},
		Access:   []tool.Access{fsAccess(resolve(env, path), tool.AccessWrite)},
		Tracking: tool.Tracking{Level: tool.TrackingExact, Paths: []string{path}},
		Preview:  preview,
	}, nil
}

func (editTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	path := aliasString(m, "file_path", "path")
	oldText := aliasString(m, "old_string", "oldText")
	newText := aliasString(m, "new_string", "newText")
	replaceAll := boolArg(m, "replace_all", false)
	abs := resolve(env, path)
	state := readStateOf(env)

	if oldText == newText {
		return tool.ErrorResult("No changes to make: old_string and new_string are exactly the same."), nil
	}

	info, err := os.Stat(abs)
	if errors.Is(err, os.ErrNotExist) {
		if oldText != "" {
			message := "File does not exist."
			if suggestion := suggestSimilarFile(abs); suggestion != "" {
				message += " Did you mean " + suggestion + "?"
			}
			return tool.ErrorResult(message), nil
		}
		if err := AtomicWrite(abs, []byte(newText), 0o644); err != nil {
			return tool.ErrorResult(fmt.Sprintf("Cannot create %s: %v", path, err)), nil
		}
		if state != nil {
			if st, err := os.Stat(abs); err == nil {
				state.Remember(abs, tool.ReadEntry{
					Content: newText, Hash: tool.HashBytes([]byte(newText)), Offset: 1,
					Size: st.Size(), ModTime: st.ModTime(), Source: "edit",
				})
			}
		}
		result := tool.TextResult("The file " + path + " has been created successfully. (file state is current in your context — no need to Read it back)")
		result.Display = diffDisplay(path, "", newText)
		return result, nil
	}
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot inspect %s: %v", path, err)), nil
	}
	if info.IsDir() {
		return tool.ErrorResult(fmt.Sprintf("%s is a directory; cannot edit it.", path)), nil
	}
	if info.Size() > editMaxFileBytes {
		return tool.ErrorResult(fmt.Sprintf("File is too large to edit (%s). Maximum editable file size is %s.", formatSize(info.Size()), formatSize(editMaxFileBytes))), nil
	}
	if state != nil {
		if issue := readStateIssue(state, abs, info); issue != "" {
			return tool.ErrorResult(issue), nil
		}
	}
	file, err := ReadTextFile(abs)
	if err != nil {
		if errors.Is(err, ErrBinaryFile) {
			return tool.ErrorResult("File is not valid UTF-8 or a supported legacy encoding (GB2312, GBK, GB18030), or it is binary. Edit never converts a file's encoding on its own, so nothing was written. Make the change with a shell command that reads and writes it in its own encoding, or ask the user whether to convert it to UTF-8 first."), nil
		}
		return tool.ErrorResult(fmt.Sprintf("Cannot read %s: %v", path, err)), nil
	}
	content := toLF(file.Text)
	oldText = toLF(oldText)
	newText = toLF(newText)

	if oldText == "" {
		if strings.TrimSpace(content) != "" {
			return tool.ErrorResult("Cannot create new file - file already exists."), nil
		}
		return writeEdited(path, abs, file, content, newText, state, false)
	}
	if strings.HasSuffix(strings.ToLower(abs), ".ipynb") {
		return tool.ErrorResult("File is a Jupyter Notebook. Edit does not change .ipynb files; change the notebook JSON with a shell command or script instead."), nil
	}

	match := findEditMatch(content, oldText, replaceAll)
	switch match.Status {
	case "not_found":
		note := ""
		if strings.Contains(oldText, `\u`) {
			note = "\n(note: Edit also tried swapping \\uXXXX escapes and their characters; neither form matched, so the mismatch is likely elsewhere in old_string. Re-read the file and copy the exact surrounding text.)"
		}
		return tool.ErrorResult("String to replace not found in file.\nString: " + oldText + note), nil
	case "ambiguous":
		return tool.ErrorResult(fmt.Sprintf("Found %d matches, but the edit is ambiguous. Provide more surrounding context or set replace_all to true.", match.CandidateCount)), nil
	}
	count := countOccurrences(content, match.ActualString)
	if !replaceAll && count > 1 {
		return tool.ErrorResult(fmt.Sprintf("old_string is not unique in the file (%d occurrences). Provide more surrounding context or set replace_all to true.", count)), nil
	}
	actualNew := preserveQuoteStyle(oldText, match.ActualString, normalizeReplacementForMatch(match.Strategy, newText))
	updated := applyEdit(content, match.ActualString, actualNew, replaceAll)
	return writeEdited(path, abs, file, content, updated, state, replaceAll)
}

// writeEdited writes an edited file back in its original encoding and line
// endings, records the new view, and attaches the diff.
func writeEdited(path, abs string, file TextFile, oldText, newText string, state *tool.ReadState, replaceAll bool) (tool.Result, error) {
	data, err := EncodeText(newText, file.Encoding, file.LineEnding)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot encode the edited file: %v", err)), nil
	}
	if err := AtomicWrite(abs, data, file.Mode); err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot write %s: %v", path, err)), nil
	}
	if state != nil {
		if st, err := os.Stat(abs); err == nil {
			state.Remember(abs, tool.ReadEntry{
				Content: newText, Hash: tool.HashBytes(data), Offset: 1,
				Size: st.Size(), ModTime: st.ModTime(), Source: "edit", Mode: file.Mode,
			})
		}
	}
	message := "The file " + path + " has been updated successfully. (file state is current in your context — no need to Read it back)"
	if replaceAll {
		message = "The file " + path + " has been updated successfully. All occurrences were replaced. (file state is current in your context — no need to Read it back)"
	}
	result := tool.TextResult(message)
	result.Display = diffDisplay(path, oldText, newText)
	return result, nil
}
