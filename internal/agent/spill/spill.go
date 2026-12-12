// Package spill keeps oversized tool output recoverable. A result larger than
// a tool's inline limit is written whole under the data directory and handed to
// the model as a reference (`local://3`), not a file path: the model gets a
// preview, and read (offset/limit) and grep resolve the reference back to the
// file. Nothing is lost, one call costs at most about 16 KB of context, and the
// reference survives a path change or a session move because it is an id, not a
// location.
package spill

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/core"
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

// ArtifactDir is the directory under the spiller root that holds artifacts.
const ArtifactDir = "artifacts"

// Spiller writes oversized results under Dir. The zero value is not usable;
// use New. A Spiller must not be copied after first use.
type Spiller struct {
	Dir string
	// once keeps the age-based prune to one pass per executor.
	once sync.Once
	// mu serializes id allocation so two parallel tool calls cannot claim the
	// same artifact number.
	mu sync.Mutex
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

// Spilled is a saved result and the pieces the caller needs.
type Spilled struct {
	// Preview replaces the result's content.
	Preview string
	// Note names the reference and its backing file; the caller keeps it
	// outside an untrusted-data frame.
	Note string
	// Ref is the addressable form, such as local://3.
	Ref string
}

// Write saves content for the model to page through. ok is false when the file
// cannot be written; the caller then truncates instead.
func (s *Spiller) Write(session core.SessionID, tool, content string) (Spilled, bool) {
	if s == nil || content == "" {
		return Spilled{}, false
	}
	ref, path, ok := s.put(session, content)
	if !ok {
		return Spilled{}, false
	}
	head, tail := DefaultHead, DefaultTail
	if tool == "shell" {
		head, tail = ShellHead, ShellTail
	}
	preview := Render(content, head, tail)
	note := fmt.Sprintf("[harness] The output above is %d bytes (%d lines), too long to show whole: only its beginning and end are shown. Read the rest with read file_path=%q (offset/limit) or search it with grep path=%q; the stored file is %s.",
		len(content), preview.TotalLines, ref, ref, path)
	return Spilled{Preview: preview.Text, Note: note, Ref: ref}, true
}

// Put stores body for the session and returns its reference. It is how a
// compaction method keeps evidence it is about to drop from the context.
func (s *Spiller) Put(session core.SessionID, body string) (string, bool) {
	ref, _, ok := s.put(session, body)
	return ref, ok
}

// Locate resolves a reference written by Put to the file that backs it. A
// reference is only ever `local://<digits>`, so a model-written path cannot
// escape the session's artifact directory.
func (s *Spiller) Locate(session core.SessionID, ref string) (string, bool) {
	if s == nil || s.Dir == "" {
		return "", false
	}
	n, ok := ParseRef(ref)
	if !ok {
		return "", false
	}
	path := filepath.Join(s.Dir, ArtifactDir, safeName(string(session), "none"), strconv.Itoa(n)+".log")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", false
	}
	return path, true
}

// ParseRef returns the number in a reference. It accepts the bare form and the
// file name a model may echo back from a directory listing.
func ParseRef(ref string) (int, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(ref), core.ArtifactScheme)
	if !ok {
		return 0, false
	}
	rest = strings.TrimSuffix(rest, ".log")
	if rest == "" {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// put allocates the session's next artifact number and writes body. Claims use
// exclusive create, so an id is never issued twice even if a model wrote a file
// with the same name.
func (s *Spiller) put(session core.SessionID, body string) (string, string, bool) {
	if s == nil || s.Dir == "" || body == "" {
		return "", "", false
	}
	s.once.Do(func() { s.prune(time.Now()) })
	dir := filepath.Join(s.Dir, ArtifactDir, safeName(string(session), "none"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := nextID(dir)
	for attempt := 0; attempt < 100; attempt++ {
		path := filepath.Join(dir, strconv.Itoa(n)+".log")
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if os.IsExist(err) {
				n++
				continue
			}
			return "", "", false
		}
		_, writeErr := f.WriteString(body)
		closeErr := f.Close()
		if writeErr != nil || closeErr != nil {
			_ = os.Remove(path)
			return "", "", false
		}
		return core.ArtifactScheme + strconv.Itoa(n), path, true
	}
	return "", "", false
}

// nextID returns one past the highest artifact number already on disk, so ids
// only move forward across a restart.
func nextID(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	maxID := -1
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".log")
		if name == entry.Name() {
			continue
		}
		n, err := strconv.Atoi(name)
		if err != nil || n <= maxID {
			continue
		}
		maxID = n
	}
	return maxID + 1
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

// safeName turns a session id into a file name component. Empty input becomes
// fallback.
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
	root := filepath.Join(s.Dir, ArtifactDir)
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
