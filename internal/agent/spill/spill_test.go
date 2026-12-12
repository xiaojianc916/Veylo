package spill

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"veylo/internal/agent/core"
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
	spilled, ok := s.Write("s_1", "shell", content)
	if !ok {
		t.Fatal("write failed")
	}
	files, err := filepath.Glob(filepath.Join(dir, ArtifactDir, "s_1", "*.log"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v", files, err)
	}
	saved, err := os.ReadFile(files[0])
	if err != nil || string(saved) != content {
		t.Fatalf("saved %d bytes, %v", len(saved), err)
	}
	if spilled.Ref != "local://0" {
		t.Fatalf("ref = %q", spilled.Ref)
	}
	if !strings.Contains(spilled.Note, spilled.Ref) {
		t.Fatalf("note does not name the reference: %q", spilled.Note)
	}
	if len(spilled.Preview) >= len(content) {
		t.Fatal("preview is not shorter")
	}
}

func TestLocateResolvesOnlySessionArtifacts(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	ref, ok := s.Put("s_1", "first")
	if !ok {
		t.Fatal("put failed")
	}
	path, ok := s.Locate("s_1", ref)
	if !ok {
		t.Fatalf("locate %s failed", ref)
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "first" {
		t.Fatalf("body = %q, %v", body, err)
	}
	// Another session must not reach it, and neither must a path-shaped ref.
	if _, ok := s.Locate("s_2", ref); ok {
		t.Fatal("another session resolved the ref")
	}
	for _, bad := range []string{"local://", "local://../1", "local://1/../2", "local:1", "file://1", "local://x"} {
		if _, ok := s.Locate("s_1", bad); ok {
			t.Fatalf("%q resolved", bad)
		}
	}
}

func TestIDsMoveForwardAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	first, ok := New(dir).Put("s_1", "a")
	if !ok {
		t.Fatal("put failed")
	}
	// A fresh spiller over the same directory must not reuse the number.
	second, ok := New(dir).Put("s_1", "b")
	if !ok {
		t.Fatal("put failed")
	}
	if first == second {
		t.Fatalf("id reused: %q", first)
	}
}

func TestConcurrentPutsGetDistinctIDs(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	var wg sync.WaitGroup
	refs := make([]string, 8)
	for i := range refs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ref, ok := s.Put(core.SessionID("s_1"), "body")
			if !ok {
				return
			}
			refs[i] = ref
		}(i)
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, ref := range refs {
		if ref == "" {
			t.Fatal("a put failed")
		}
		if seen[ref] {
			t.Fatalf("duplicate id %q", ref)
		}
		seen[ref] = true
	}
}

func TestParseRef(t *testing.T) {
	cases := map[string]int{"local://0": 0, "local://12": 12, "local://7.log": 7}
	for ref, want := range cases {
		got, ok := ParseRef(ref)
		if !ok || got != want {
			t.Fatalf("ParseRef(%q) = %d, %v", ref, got, ok)
		}
	}
	for _, ref := range []string{"", "local://", "local://-1", "local://1.5", "/tmp/local://1"} {
		if _, ok := ParseRef(ref); ok {
			t.Fatalf("ParseRef(%q) accepted", ref)
		}
	}
}

func TestPruneRemovesIdleSessions(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	old := filepath.Join(dir, ArtifactDir, "old")
	fresh := filepath.Join(dir, ArtifactDir, "fresh")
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
