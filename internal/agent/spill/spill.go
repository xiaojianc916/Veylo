// Package spill keeps oversized tool output recoverable. A result larger than
// a tool's inline limit is written whole under the data directory, and the
// model gets a preview instead: the beginning and the end, cut at line
// boundaries, plus a note naming the file. Nothing is lost, and one call costs
// at most about 16 KB of context; read (offset/limit) and grep can page
// through the rest.
package spill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Preview sizes in bytes. Shell output keeps more of its end because errors
// and exit codes come last; everything else keeps more of its beginning.
const (
	ShellHead   = 4 << 10
	ShellTail   = 12 << 10
	DefaultHead = 12 << 10
	DefaultTail = 4 << 10
)

// MaxAgeDays is how long saved outputs survive without a new spill in their
// session.
const MaxAgeDays = 14

// Spiller writes oversized results under Dir. The zero value is not usable;
// use New. A Spiller must not be copied after first use.
type Spiller struct {
	Dir string
	// once keeps the age-based prune to one pass per executor.
	once sync.Once
}

// New returns a Spiller rooted at dir (the host's data directory).
func New(dir string) *Spiller {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	return &Spiller{Dir: dir}
}

// Preview is what the model sees in place of the full output.
type Preview struct {
	Text       string
	TotalLines int
	ShownLines int
}

// Spilled is a saved result and the two pieces the caller needs.
type Spilled struct {
	// Preview replaces the result's content.
	Preview string
	// Note names the file; the caller keeps it outside an untrusted-data frame.
	Note string
}

// Write saves content for the model to page through. ok is false when the file
// cannot be written; the caller then truncates instead.
func (s *Spiller) Write(session, callID, tool, content string) (Spilled, bool) {
	if s == nil || s.Dir == "" || content == "" {
		return Spilled{}, false
	}
	s.once.Do(func() { s.prune(time.Now()) })
	dir := filepath.Join(s.Dir, "tool-output", safeName(session, "none"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Spilled{}, false
	}
	name := safeName(callID, "output")
	path := filepath.Join(dir, name+".txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return Spilled{}, false
	}
	head, tail := DefaultHead, DefaultTail
	if tool == "shell" {
		head, tail = ShellHead, ShellTail
	}
	preview := Render(content, head, tail)
	note := fmt.Sprintf("[harness] The output above is %d bytes (%d lines), too long to show whole: only its beginning and end are shown. The full output is saved at %s; page through it with read (offset/limit) or search it with grep (path).",
		len(content), preview.TotalLines, path)
	return Spilled{Preview: preview.Text, Note: note}, true
}

// Render returns the first headMax and last tailMax bytes of s, each cut back
// to a whole line where there is one, around a marker that says how much was
// left out. s must be longer than headMax+tailMax.
func Render(s string, headMax, tailMax int) Preview {
	if headMax < 0 {
		headMax = 0
	}
	if tailMax < 0 {
		tailMax = 0
	}
	if headMax+tailMax >= len(s) {
		return Preview{Text: s, TotalLines: lineCount(s), ShownLines: lineCount(s)}
	}
	head := headMax
	for head > 0 && s[head]&0xC0 == 0x80 {
		head--
	}
	if i := strings.LastIndexByte(s[:head], '\n'); i > 0 {
		head = i + 1
	}
	tail := len(s) - tailMax
	for tail < len(s) && s[tail]&0xC0 == 0x80 {
		tail++
	}
	if i := strings.IndexByte(s[tail:], '\n'); i >= 0 && tail+i+1 < len(s) {
		tail += i + 1
	}
	total := lineCount(s)
	shown := lineCount(s[head:tail])
	text := fmt.Sprintf("%s%s[… %d lines (%d bytes) not shown …]\n%s",
		s[:head], newlineUnlessEmpty(s[:head]), total-shown, tail-head, s[tail:])
	return Preview{Text: text, TotalLines: total, ShownLines: shown}
}

func lineCount(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

func newlineUnlessEmpty(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return ""
	}
	return "\n"
}

// safeName turns a session or call id into a file name component. Empty input
// becomes fallback.
func safeName(value, fallback string) string {
	var b strings.Builder
	for i := 0; i < len(value) && b.Len() < 96; i++ {
		c := value[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('_')
	}
	if b.Len() == 0 {
		return fallback
	}
	return b.String()
}

// prune removes sessions whose saved outputs are older than MaxAgeDays. It runs
// once per Spiller; every failure is ignored, because a locked file on Windows
// must not break a tool call.
func (s *Spiller) prune(now time.Time) {
	root := filepath.Join(s.Dir, "tool-output")
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := now.Add(-MaxAgeDays * 24 * time.Hour)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(root, entry.Name()))
	}
}
