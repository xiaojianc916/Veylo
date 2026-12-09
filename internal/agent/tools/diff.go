package tools

import (
	"encoding/json"
	"fmt"
)

// DiffHunk is the structured diff stored in tool display data. It mirrors the
// shape the timeline renderer will use: unified hunks with three lines of
// context, line numbers and prefixed lines.
type DiffHunk struct {
	OldStart int      `json:"oldStart"`
	OldLines int      `json:"oldLines"`
	NewStart int      `json:"newStart"`
	NewLines int      `json:"newLines"`
	Lines    []string `json:"lines"`
}

// DiffDocument is the display document for a file change.
type DiffDocument struct {
	Kind  string     `json:"kind"`
	Path  string     `json:"path"`
	Hunks []DiffHunk `json:"hunks"`
	// Additions and Deletions let the UI show a summary without walking the
	// hunks.
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
	// Truncated marks a diff too large to embed; the edit still succeeds.
	Truncated bool `json:"truncated,omitempty"`
}

// diffConstants bound the work a single edit may spend on its display data.
const (
	diffContextLines = 3
	diffMaxHunks     = 400
	diffMaxLines     = 8000
	// diffMaxOps bounds the Myers search. The trace table is O(ops²), so a
	// large rewrite degrades to a coarse replacement instead of allocating
	// hundreds of megabytes for a display-only diff.
	diffMaxOps = 800
)

// createDiff computes line hunks between two texts. It returns nil when the
// texts are equal. The algorithm is Myers O(ND); sizes are bounded first so a
// pathological diff cannot allocate without limit.
func createDiff(path, oldText, newText string) []DiffHunk {
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)
	if oldText == newText {
		return nil
	}
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}
	ops := make([]diffOp, 0, prefix+len(oldLines)+len(newLines)+suffix)
	for _, line := range oldLines[:prefix] {
		ops = append(ops, diffOp{kind: opEqual, line: line})
	}
	ops = append(ops, diffOps(oldLines[prefix:len(oldLines)-suffix], newLines[prefix:len(newLines)-suffix])...)
	for _, line := range oldLines[len(oldLines)-suffix:] {
		ops = append(ops, diffOp{kind: opEqual, line: line})
	}
	return hunksFromOps(ops, diffContextLines)
}

type diffOpKind uint8

const (
	opEqual diffOpKind = iota
	opDelete
	opInsert
)

type diffOp struct {
	kind diffOpKind
	line string
}

// diffOps returns the edit script in order.
func diffOps(a, b []string) []diffOp {
	n, m := len(a), len(b)
	if n == 0 {
		return inserts(b)
	}
	if m == 0 {
		return deletes(a)
	}
	max := n + m
	if max > diffMaxOps {
		// Degrade to a coarse replacement rather than spending seconds on a
		// huge file. The tool result still tells the model what changed.
		return append(deletes(a), inserts(b)...)
	}
	offset := max
	v := make([]int, 2*max+1)
	for i := range v {
		v[i] = 0
	}
	// trace[d] is v after round d-1; it is what backtracking needs.
	trace := make([][]int, 0, max+1)
	var finalD int
	found := false
	for d := 0; d <= max && !found; d++ {
		trace = append(trace, append([]int(nil), v...))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				finalD = d
				found = true
				break
			}
		}
	}
	return backtrack(trace, a, b, finalD, offset)
}

func backtrack(trace [][]int, a, b []string, d, offset int) []diffOp {
	x, y := len(a), len(b)
	var ops []diffOp
	for round := d; round > 0; round-- {
		v := trace[round]
		k := x - y
		var prevK int
		if k == -round || (k != round && v[offset+k-1] < v[offset+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := v[offset+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			ops = append(ops, diffOp{kind: opEqual, line: a[x]})
		}
		if x == prevX {
			y--
			ops = append(ops, diffOp{kind: opInsert, line: b[y]})
		} else {
			x--
			ops = append(ops, diffOp{kind: opDelete, line: a[x]})
		}
	}
	for x > 0 && y > 0 {
		x--
		y--
		ops = append(ops, diffOp{kind: opEqual, line: a[x]})
	}
	for y > 0 {
		y--
		ops = append(ops, diffOp{kind: opInsert, line: b[y]})
	}
	for x > 0 {
		x--
		ops = append(ops, diffOp{kind: opDelete, line: a[x]})
	}
	// Backtracking produced the script in reverse order.
	for i, j := 0, len(ops)-1; i < j; i, j = i+1, j-1 {
		ops[i], ops[j] = ops[j], ops[i]
	}
	return ops
}

func inserts(lines []string) []diffOp {
	out := make([]diffOp, len(lines))
	for i, line := range lines {
		out[i] = diffOp{kind: opInsert, line: line}
	}
	return out
}

func deletes(lines []string) []diffOp {
	out := make([]diffOp, len(lines))
	for i, line := range lines {
		out[i] = diffOp{kind: opDelete, line: line}
	}
	return out
}

// hunksFromOps groups changed ops with surrounding equality context.
func hunksFromOps(ops []diffOp, context int) []DiffHunk {
	var changed []int
	for i, op := range ops {
		if op.kind != opEqual {
			changed = append(changed, i)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	// Group changed indices whose gaps are within twice the context.
	type span struct{ lo, hi int }
	var spans []span
	cur := span{lo: changed[0], hi: changed[0]}
	for _, idx := range changed[1:] {
		if idx-cur.hi <= 2*context+1 {
			cur.hi = idx
			continue
		}
		spans = append(spans, cur)
		cur = span{lo: idx, hi: idx}
	}
	spans = append(spans, cur)

	oldLine, newLine := 1, 1
	pos := 0
	var hunks []DiffHunk
	totalLines := 0
	for _, sp := range spans {
		if len(hunks) >= diffMaxHunks || totalLines >= diffMaxLines {
			break
		}
		lo := max(0, sp.lo-context)
		hi := min(len(ops), sp.hi+context+1)
		// Advance counters over the skipped region.
		for pos < lo {
			switch ops[pos].kind {
			case opEqual:
				oldLine++
				newLine++
			case opDelete:
				oldLine++
			case opInsert:
				newLine++
			}
			pos++
		}
		hunk := DiffHunk{OldStart: oldLine, NewStart: newLine}
		for pos < hi {
			op := ops[pos]
			switch op.kind {
			case opEqual:
				hunk.Lines = append(hunk.Lines, " "+op.line)
				hunk.OldLines++
				hunk.NewLines++
				oldLine++
				newLine++
			case opDelete:
				hunk.Lines = append(hunk.Lines, "-"+op.line)
				hunk.OldLines++
				oldLine++
			case opInsert:
				hunk.Lines = append(hunk.Lines, "+"+op.line)
				hunk.NewLines++
				newLine++
			}
			pos++
		}
		totalLines += len(hunk.Lines)
		hunks = append(hunks, hunk)
	}
	return hunks
}

// diffDisplay builds the JSON display document for a change.
func diffDisplay(path, oldText, newText string) json.RawMessage {
	hunks := createDiff(path, oldText, newText)
	additions, deletions := 0, 0
	for _, hunk := range hunks {
		for _, line := range hunk.Lines {
			if len(line) == 0 {
				continue
			}
			switch line[0] {
			case '+':
				additions++
			case '-':
				deletions++
			}
		}
	}
	doc := DiffDocument{
		Kind: "diff", Path: path, Hunks: hunks,
		Additions: additions, Deletions: deletions,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil
	}
	if len(raw) > 256<<10 {
		doc.Hunks = nil
		doc.Truncated = true
		raw, _ = json.Marshal(doc)
	}
	return raw
}

// diffSummary is the one-line count shown in the model-visible result.
func diffSummary(hunks []DiffHunk) string {
	added, removed := 0, 0
	for _, hunk := range hunks {
		for _, line := range hunk.Lines {
			if len(line) == 0 {
				continue
			}
			switch line[0] {
			case '+':
				added++
			case '-':
				removed++
			}
		}
	}
	if added == 0 && removed == 0 {
		return ""
	}
	return fmt.Sprintf("+%d -%d", added, removed)
}
