// Oversized results are stored under the data directory and handed to the model
// as a `local://<digits>` reference: one call costs about 16 KB of context, and
// the reference survives a session move because it is an id, not a location.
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

const (
	ShellHead   = 4 << 10
	ShellTail   = 12 << 10
	DefaultHead = 12 << 10
	DefaultTail = 4 << 10
)

const MaxAgeDays = 14

const ArtifactDir = "artifacts"

// Spiller writes oversized results under Dir. The zero value is not usable;
// use New. A Spiller must not be copied after first use.
type Spiller struct {
	Dir  string
	once sync.Once
	mu   sync.Mutex
}

func New(dir string) *Spiller {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	return &Spiller{Dir: dir}
}

type Preview struct {
	Text       string
	TotalLines int
	ShownLines int
}

type Spilled struct {
	Preview string
	Note    string
	Ref     string
}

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
