package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
)

// patchSection is one file operation parsed from an ApplyPatch body.
type patchSection struct {
	kind        string // add, delete, update
	path        string
	movePath    string
	contents    string
	chunks      []patchChunk
	original    string
	encoding    TextEncoding
	lineEnding  string
	mode        os.FileMode
	newContents string
	existed     bool
}

type patchChunk struct {
	oldLines      []string
	newLines      []string
	changeContext string
	endOfFile     bool
}

const (
	patchBeginMarker = "*** Begin Patch"
	patchEndMarker   = "*** End Patch"
	patchAddHeader   = "*** Add File:"
	patchDelete      = "*** Delete File:"
	patchUpdate      = "*** Update File:"
	patchMove        = "*** Move to:"
	patchEndOfFile   = "*** End of File"
)

func patchSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object","required":["patch_text"],
		"properties":{
			"patch_text":{"type":"string","description":"The patch body, from *** Begin Patch to *** End Patch"}
		}
	}`)
}

func patchSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/fs/apply_patch", Title: "Apply patch", MaxEffects: tool.EffectWrite,
		Description: "Apply structured file patches with verification before writing.\n\n" +
			"The patch must start with `*** Begin Patch` and end with `*** End Patch`.\n" +
			"Use `*** Update File: <path>` with `@@` hunks for existing files. Prefix context lines with a space, removed lines with `-`, and added lines with `+`.\n" +
			"Use `*** Add File: <path>` for new files and prefix every content line with `+`.\n" +
			"Use `*** Delete File: <path>` only when deleting the file is intentional.",
		Schema: patchSchema(), MaxOutput: 32 << 10,
		Timeout: 60 * time.Second,
	}
}

type applyPatchTool struct{}

func (applyPatchTool) Spec() tool.Spec { return patchSpec() }

func (applyPatchTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	body := aliasString(m, "patch_text", "patch", "input")
	if strings.TrimSpace(body) == "" {
		return tool.Plan{}, errors.New("patch_text is required")
	}
	sections, err := parseStructuredPatch(body)
	if err != nil {
		return tool.Plan{}, err
	}
	plan := tool.Plan{Effects: tool.EffectWrite}
	for _, section := range sections {
		if err := refuseArtifact(section.path); err != nil {
			return tool.Plan{}, err
		}
		plan.Targets = append(plan.Targets, pathTarget(section.path))
		plan.Access = append(plan.Access, fsAccess(resolve(env, section.path), tool.AccessWrite))
		plan.Tracking.Paths = append(plan.Tracking.Paths, section.path)
		if section.movePath != "" {
			plan.Targets = append(plan.Targets, pathTarget(section.movePath))
			plan.Access = append(plan.Access, fsAccess(resolve(env, section.movePath), tool.AccessWrite))
			plan.Tracking.Paths = append(plan.Tracking.Paths, section.movePath)
		}
	}
	plan.Tracking.Level = tool.TrackingExact
	return plan, nil
}

func (applyPatchTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	body := aliasString(m, "patch_text", "patch", "input")
	sections, err := parseStructuredPatch(body)
	if err != nil {
		return tool.ErrorResult("Invalid patch: " + err.Error()), nil
	}
	if len(sections) == 0 {
		return tool.ErrorResult("Invalid patch: empty patch."), nil
	}

	// Verify every section before writing any of them, so a bad hunk in the
	// third file does not leave the first two half-applied.
	for i := range sections {
		if err := inspectPatchSection(env, &sections[i]); err != nil {
			return tool.ErrorResult(err.Error()), nil
		}
	}
	for _, section := range sections {
		if err := commitPatchSection(env, section); err != nil {
			return tool.ErrorResult(err.Error()), nil
		}
	}
	summary := make([]string, 0, len(sections))
	files := make([]map[string]any, 0, len(sections))
	for _, section := range sections {
		marker := "M"
		switch section.kind {
		case "add":
			marker = "A"
		case "delete":
			marker = "D"
		}
		target := section.path
		if section.movePath != "" {
			marker = "R"
			target = section.path + " -> " + section.movePath
		}
		summary = append(summary, marker+" "+target)
		files = append(files, map[string]any{
			"path": target, "kind": section.kind,
			"hunks": createDiff(section.path, section.original, section.newContents),
		})
	}
	display, _ := json.Marshal(map[string]any{"kind": "patch", "files": files})
	return tool.Result{
		Content: []core.Part{{Kind: core.PartText, Text: "Patch applied successfully.\n" + strings.Join(summary, "\n")}},
		Display: display,
	}, nil
}

// parseStructuredPatch parses the patch body. It accepts a heredoc wrapper,
// because that is how the model sometimes writes the body.
func parseStructuredPatch(text string) ([]patchSection, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = stripHeredoc(text)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	begin, end := -1, -1
	for i, line := range lines {
		if strings.TrimSpace(line) == patchBeginMarker && begin < 0 {
			begin = i
		}
		if strings.TrimSpace(line) == patchEndMarker && begin >= 0 {
			end = i
			break
		}
	}
	if begin < 0 || end < 0 || begin >= end {
		return nil, errors.New("missing Begin/End markers")
	}
	var sections []patchSection
	for i := begin + 1; i < end; {
		line := lines[i]
		switch {
		case strings.HasPrefix(line, patchAddHeader):
			path := strings.TrimSpace(strings.TrimPrefix(line, patchAddHeader))
			if path == "" {
				return nil, errors.New("missing path for Add File")
			}
			var content []string
			i++
			for i < end && !isPatchSectionHeader(lines[i]) {
				if !strings.HasPrefix(lines[i], "+") {
					return nil, fmt.Errorf("invalid add file line: %s", lines[i])
				}
				content = append(content, lines[i][1:])
				i++
			}
			sections = append(sections, patchSection{
				kind: "add", path: path, contents: strings.Join(content, "\n") + "\n",
			})
		case strings.HasPrefix(line, patchDelete):
			sections = append(sections, patchSection{kind: "delete", path: strings.TrimSpace(strings.TrimPrefix(line, patchDelete))})
			i++
		case strings.HasPrefix(line, patchUpdate):
			path := strings.TrimSpace(strings.TrimPrefix(line, patchUpdate))
			if path == "" {
				return nil, errors.New("missing path for Update File")
			}
			i++
			movePath := ""
			if i < end && strings.HasPrefix(lines[i], patchMove) {
				movePath = strings.TrimSpace(strings.TrimPrefix(lines[i], patchMove))
				i++
			}
			chunks, next, err := parsePatchChunks(lines, i, end)
			if err != nil {
				return nil, err
			}
			sections = append(sections, patchSection{kind: "update", path: path, movePath: movePath, chunks: chunks})
			i = next
		default:
			if strings.TrimSpace(line) == "" {
				i++
				continue
			}
			return nil, fmt.Errorf("invalid patch section header: %s", line)
		}
	}
	return sections, nil
}

// stripHeredoc unwraps a body pasted as "cat <<'EOF' ... EOF". RE2 has no
// backreferences, so the delimiter is matched against the last line directly.
func stripHeredoc(text string) string {
	trimmed := strings.TrimSpace(text)
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 2 {
		return text
	}
	match := regexp.MustCompile(`^(?:cat\s+)?<<['"]?([A-Za-z0-9_]+)['"]?\s*$`).FindStringSubmatch(strings.TrimSpace(lines[0]))
	if match == nil {
		return text
	}
	if strings.TrimSpace(lines[len(lines)-1]) != match[1] {
		return text
	}
	return strings.Join(lines[1:len(lines)-1], "\n")
}

func parsePatchChunks(lines []string, start, end int) ([]patchChunk, int, error) {
	var chunks []patchChunk
	i := start
	for i < end && !isPatchSectionHeader(lines[i]) {
		header := lines[i]
		if !strings.HasPrefix(header, "@@") {
			if strings.TrimSpace(header) == "" {
				i++
				continue
			}
			return nil, i, fmt.Errorf("invalid update hunk header: %s", header)
		}
		chunk := patchChunk{changeContext: strings.TrimSpace(header[2:])}
		i++
		for i < end && !strings.HasPrefix(lines[i], "@@") && !isPatchSectionHeader(lines[i]) {
			line := lines[i]
			if line == patchEndOfFile {
				chunk.endOfFile = true
				i++
				break
			}
			switch {
			case strings.HasPrefix(line, " "):
				chunk.oldLines = append(chunk.oldLines, line[1:])
				chunk.newLines = append(chunk.newLines, line[1:])
			case strings.HasPrefix(line, "-"):
				chunk.oldLines = append(chunk.oldLines, line[1:])
			case strings.HasPrefix(line, "+"):
				chunk.newLines = append(chunk.newLines, line[1:])
			default:
				return nil, i, fmt.Errorf("invalid update hunk line: %s", line)
			}
			i++
		}
		chunks = append(chunks, chunk)
	}
	return chunks, i, nil
}

func isPatchSectionHeader(line string) bool {
	return strings.HasPrefix(line, patchAddHeader) ||
		strings.HasPrefix(line, patchDelete) ||
		strings.HasPrefix(line, patchUpdate) ||
		strings.TrimSpace(line) == patchEndMarker
}

// inspectPatchSection reads and verifies one section without writing.
func inspectPatchSection(env tool.Env, section *patchSection) error {
	abs := resolve(env, section.path)
	_, err := os.Stat(abs)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot inspect %s: %w", section.path, err)
	}
	section.existed = exists
	switch section.kind {
	case "add":
		if exists {
			return fmt.Errorf("File already exists: %s", section.path)
		}
		section.newContents = section.contents
		section.encoding = EncodingUTF8
		section.lineEnding = "\n"
		section.mode = 0o644
		return nil
	case "delete":
		if !exists {
			return fmt.Errorf("File not found: %s", section.path)
		}
		file, err := ReadTextFile(abs)
		if err != nil {
			return fmt.Errorf("cannot read %s: %w", section.path, err)
		}
		section.original = file.Text
		section.encoding, section.lineEnding, section.mode = file.Encoding, file.LineEnding, file.Mode
		return nil
	case "update":
		if !exists {
			return fmt.Errorf("File not found: %s", section.path)
		}
		if len(section.chunks) == 0 {
			return fmt.Errorf("Update file section has no hunks: %s", section.path)
		}
		file, err := ReadTextFile(abs)
		if err != nil {
			return fmt.Errorf("cannot read %s: %w", section.path, err)
		}
		patched, err := derivePatchedContent(file.Text, section.chunks)
		if err != nil {
			return fmt.Errorf("%s: %w", section.path, err)
		}
		section.original = file.Text
		section.newContents = patched
		section.encoding, section.lineEnding, section.mode = file.Encoding, file.LineEnding, file.Mode
		if section.movePath != "" {
			if _, err := os.Stat(resolve(env, section.movePath)); err == nil {
				return fmt.Errorf("Move target already exists: %s", section.movePath)
			}
		}
		return nil
	}
	return fmt.Errorf("unknown patch section %q", section.kind)
}

func commitPatchSection(env tool.Env, section patchSection) error {
	abs := resolve(env, section.path)
	state := readStateOf(env)
	switch section.kind {
	case "delete":
		if err := os.Remove(abs); err != nil {
			return fmt.Errorf("cannot delete %s: %w", section.path, err)
		}
		if state != nil {
			state.Forget(abs)
		}
		return nil
	case "add":
		if err := AtomicWrite(abs, []byte(section.newContents), section.mode); err != nil {
			return fmt.Errorf("cannot write %s: %w", section.path, err)
		}
		markPatched(state, abs, section.newContents)
		return nil
	case "update":
		target := abs
		if section.movePath != "" {
			target = resolve(env, section.movePath)
		}
		data, err := EncodeText(section.newContents, section.encoding, section.lineEnding)
		if err != nil {
			return fmt.Errorf("cannot encode %s: %w", section.path, err)
		}
		if err := AtomicWrite(target, data, section.mode); err != nil {
			return fmt.Errorf("cannot write %s: %w", section.path, err)
		}
		if section.movePath != "" {
			if err := os.Remove(abs); err != nil {
				return fmt.Errorf("cannot remove moved source %s: %w", section.path, err)
			}
			if state != nil {
				state.Forget(abs)
			}
		}
		markPatched(state, target, section.newContents)
		return nil
	}
	return fmt.Errorf("unknown patch section %q", section.kind)
}

func markPatched(state *tool.ReadState, abs, content string) {
	if state == nil {
		return
	}
	if info, err := os.Stat(abs); err == nil {
		state.Remember(abs, tool.ReadEntry{
			Content: content, Hash: tool.HashBytes([]byte(content)), Offset: 1,
			Size: info.Size(), ModTime: info.ModTime(), Source: "patch", Mode: info.Mode(),
		})
	}
}

// derivePatchedContent applies update chunks to file content. Each chunk is
// located from the previous chunk's end; the comparator ladder tolerates
// trailing whitespace, indentation and common Unicode punctuation differences.
func derivePatchedContent(content string, chunks []patchChunk) (string, error) {
	lines := logicalLines(content)
	type replacement struct {
		start    int
		oldCount int
		newLines []string
	}
	var replacements []replacement
	lineIndex := 0
	for _, chunk := range chunks {
		if chunk.changeContext != "" {
			index := seekLines(lines, []string{chunk.changeContext}, lineIndex, false)
			if index < 0 {
				return "", fmt.Errorf("failed to find context %q", chunk.changeContext)
			}
			lineIndex = index + 1
		}
		if len(chunk.oldLines) == 0 {
			insertAt := len(lines)
			if insertAt > 0 && lines[insertAt-1] == "" {
				insertAt--
			}
			replacements = append(replacements, replacement{start: insertAt, newLines: chunk.newLines})
			continue
		}
		pattern := chunk.oldLines
		replacementLines := chunk.newLines
		found := seekLines(lines, pattern, lineIndex, chunk.endOfFile)
		if found < 0 && len(pattern) > 0 && pattern[len(pattern)-1] == "" {
			pattern = pattern[:len(pattern)-1]
			if len(replacementLines) > 0 && replacementLines[len(replacementLines)-1] == "" {
				replacementLines = replacementLines[:len(replacementLines)-1]
			}
			found = seekLines(lines, pattern, lineIndex, chunk.endOfFile)
		}
		if found < 0 {
			return "", fmt.Errorf("failed to find expected lines:\n%s", strings.Join(chunk.oldLines, "\n"))
		}
		replacements = append(replacements, replacement{start: found, oldCount: len(pattern), newLines: replacementLines})
		lineIndex = found + len(pattern)
	}
	// Apply from the end so earlier offsets stay valid.
	for i := len(replacements) - 1; i >= 0; i-- {
		r := replacements[i]
		tail := append([]string(nil), lines[r.start+r.oldCount:]...)
		lines = append(lines[:r.start], append(r.newLines, tail...)...)
	}
	if len(lines) == 0 || lines[len(lines)-1] != "" {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n"), nil
}

func logicalLines(content string) []string {
	lines := splitLines(content)
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		return lines[:len(lines)-1]
	}
	return lines
}

// seekLines finds a pattern from start using the comparator ladder.
func seekLines(lines, pattern []string, start int, eof bool) int {
	if len(pattern) == 0 {
		return -1
	}
	comparators := []func(string, string) bool{
		func(a, b string) bool { return a == b },
		func(a, b string) bool { return strings.TrimRight(a, " \t") == strings.TrimRight(b, " \t") },
		func(a, b string) bool { return strings.TrimSpace(a) == strings.TrimSpace(b) },
		func(a, b string) bool {
			return normalizeUnicodeText(strings.TrimSpace(a)) == normalizeUnicodeText(strings.TrimSpace(b))
		},
	}
	for _, compare := range comparators {
		if eof {
			fromEnd := len(lines) - len(pattern)
			if fromEnd >= start && linesMatch(lines, pattern, fromEnd, compare) {
				return fromEnd
			}
		}
		for i := start; i <= len(lines)-len(pattern); i++ {
			if linesMatch(lines, pattern, i, compare) {
				return i
			}
		}
	}
	return -1
}

func linesMatch(lines, pattern []string, start int, compare func(string, string) bool) bool {
	for offset := range pattern {
		if start+offset >= len(lines) || !compare(lines[start+offset], pattern[offset]) {
			return false
		}
	}
	return true
}

func normalizeUnicodeText(text string) string {
	return strings.NewReplacer(
		"‘", "'", "’", "'", "‚", "'", "‛", "'",
		"“", `"`, "”", `"`, "„", `"`, "‟", `"`,
		"‐", "-", "‑", "-", "‒", "-", "–", "-", "—", "-", "―", "-",
		"…", "...", "\u00a0", " ",
	).Replace(text)
}
