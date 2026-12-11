package spill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderKeepsWholeLines(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 1000; i++ {
		b.WriteString("line ")
		b.WriteString(strings.Repeat("x", 4))
		b.WriteString("\n")
	}
	// 10 bytes per line: 10_000 bytes.
	p := Render(b.String(), 105, 205)
	if !strings.HasPrefix(p.Text, "line xxxx\n") {
		t.Fatalf("head = %q", p.Text[:20])
	}
	if !strings.HasSuffix(p.Text, "line xxxx\n") {
		t.Fatalf("tail missing")
	}
	if !strings.Contains(p.Text, "lines (") {
		t.Fatalf("marker missing: %q", p.Text)
	}
	if p.TotalLines != 1000 {
		t.Fatalf("total lines = %d", p.TotalLines)
	}
}

func TestWriteSavesWholeOutputAndNamesIt(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if s == nil {
		t.Fatal("New returned nil")
	}
	content := strings.Repeat("row\n", 5000)
	spilled, ok := s.Write("s_1", "tool/01:x", "shell", content)
	if !ok {
		t.Fatal("write failed")
	}
	files, err := filepath.Glob(filepath.Join(dir, "tool-output", "s_1", "*.txt"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v", files, err)
	}
	saved, err := os.ReadFile(files[0])
	if err != nil || string(saved) != content {
		t.Fatalf("saved %d bytes, %v", len(saved), err)
	}
	if !strings.Contains(spilled.Note, files[0]) {
		t.Fatalf("note does not name the file: %q", spilled.Note)
	}
	if len(spilled.Preview) >= len(content) {
		t.Fatal("preview is not shorter")
	}
}

func TestPruneRemovesIdleSessions(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	old := filepath.Join(dir, "tool-output", "old")
	fresh := filepath.Join(dir, "tool-output", "fresh")
	for _, d := range []string{old, fresh} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().Add(-(MaxAgeDays + 1) * 24 * time.Hour)
	if err := os.Chtimes(old, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	s.prune(time.Now())
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old session kept: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh session removed: %v", err)
	}
}

func TestSafeName(t *testing.T) {
	if got := safeName("tool/01:x y", "out"); got != "tool_01_x_y" {
		t.Fatalf("safeName = %q", got)
	}
	if got := safeName("", "out"); got != "out" {
		t.Fatalf("empty safeName = %q", got)
	}
}
