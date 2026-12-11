//go:build windows

package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"veylo/internal/agent/tool"
	"veylo/internal/agent/tools"
)

// setupRg registers the builtins with ripgrep enabled, the way the app does.
func setupRg(t *testing.T) (tool.Env, map[string]tool.Tool, string) {
	t.Helper()
	root := t.TempDir()
	bin := t.TempDir()
	byName := map[string]tool.Tool{}
	for _, tl := range tools.BuiltinsWith(tools.Options{AllowPrivateHosts: true, RgBinDir: bin}) {
		byName[tool.ModelName(tl.Spec().ID)] = tl
	}
	return tool.Env{WorkspaceRoot: root}, byName, bin
}

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGrepRipgrepModesAndContext(t *testing.T) {
	env, byName, _ := setupRg(t)
	writeFile(t, env.WorkspaceRoot, "src/a.go", "alpha\nneedle\nomega\n")
	writeFile(t, env.WorkspaceRoot, "src/b.txt", "needle\n")

	res, err := run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src"})
	if err != nil || res.IsError {
		t.Fatalf("files mode = %+v, %v", res, err)
	}
	for _, want := range []string{"src/a.go", "src/b.txt"} {
		if !strings.Contains(res.Content[0].Text, want) {
			t.Fatalf("files mode missing %s: %q", want, res.Content[0].Text)
		}
	}

	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src", "output_mode": "content", "context": 1})
	if res.IsError {
		t.Fatalf("context mode = %+v", res)
	}
	text := res.Content[0].Text
	for _, want := range []string{"src/a.go-1-alpha", "src/a.go:2:needle", "src/a.go-3-omega"} {
		if !strings.Contains(text, want) {
			t.Fatalf("context output missing %q:\n%s", want, text)
		}
	}

	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src", "output_mode": "count"})
	if res.IsError || !strings.Contains(res.Content[0].Text, "src/a.go:1") {
		t.Fatalf("count mode = %+v", res)
	}

	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "NEEDLE", "path": "src", "-i": true})
	if res.IsError || !strings.Contains(res.Content[0].Text, "src/a.go") {
		t.Fatalf("case-insensitive = %+v", res)
	}

	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "alpha.ne", "path": "src", "multiline": true, "output_mode": "content"})
	if res.IsError {
		t.Fatalf("multiline = %+v", res)
	}
	// The match spans lines 1-2, so both are matched entries.
	for _, want := range []string{"src/a.go:1:alpha", "src/a.go:2:needle"} {
		if !strings.Contains(res.Content[0].Text, want) {
			t.Fatalf("multiline output missing %q:\n%s", want, res.Content[0].Text)
		}
	}
}

func TestGrepRipgrepFilters(t *testing.T) {
	env, byName, _ := setupRg(t)
	writeFile(t, env.WorkspaceRoot, "src/a.ts", "needle\n")
	writeFile(t, env.WorkspaceRoot, "src/b.tsx", "needle\n")
	writeFile(t, env.WorkspaceRoot, "src/c.js", "needle\n")

	res, _ := run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src", "type": "ts"})
	if res.IsError || strings.Contains(res.Content[0].Text, "c.js") {
		t.Fatalf("type filter = %+v", res)
	}

	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src", "glob": "*.{ts,tsx}"})
	if res.IsError || strings.Contains(res.Content[0].Text, "c.js") {
		t.Fatalf("brace glob = %+v", res)
	}
	if !strings.Contains(res.Content[0].Text, "a.ts") || !strings.Contains(res.Content[0].Text, "b.tsx") {
		t.Fatalf("brace glob dropped matches: %+v", res)
	}
}

func TestGrepRipgrepOnlyMatchingAndMultilineText(t *testing.T) {
	env, byName, _ := setupRg(t)
	writeFile(t, env.WorkspaceRoot, "one.txt", "needle and needle\n")
	writeFile(t, env.WorkspaceRoot, "multi.txt", "foo\nbar\n")

	res, _ := run(t, byName["grep"], env, map[string]any{
		"pattern": "needle", "output_mode": "content", "-o": true,
	})
	if res.IsError {
		t.Fatalf("only-matching = %+v", res)
	}
	lines := strings.Split(res.Content[0].Text, "\n")
	if len(lines) != 2 || lines[0] != "one.txt:1:needle" || lines[1] != "one.txt:1:needle" {
		t.Fatalf("only-matching output = %q", res.Content[0].Text)
	}

	res, _ = run(t, byName["grep"], env, map[string]any{
		"pattern": "foo.bar", "multiline": true, "output_mode": "content",
	})
	if res.IsError {
		t.Fatalf("multiline text = %+v", res)
	}
	text := res.Content[0].Text
	if !strings.Contains(text, "multi.txt:1:foo") || !strings.Contains(text, "multi.txt:2:bar") {
		t.Fatalf("multiline text = %q", text)
	}
}

func TestGrepRipgrepIgnoresAndHiddenFiles(t *testing.T) {
	env, byName, _ := setupRg(t)
	writeFile(t, env.WorkspaceRoot, ".ignore", "ignored/\n")
	writeFile(t, env.WorkspaceRoot, "ignored/skip.txt", "needle\n")
	writeFile(t, env.WorkspaceRoot, "kept.txt", "needle\n")
	writeFile(t, env.WorkspaceRoot, ".env", "needle\n")

	res, err := run(t, byName["grep"], env, map[string]any{"pattern": "needle"})
	if err != nil || res.IsError {
		t.Fatalf("ignored search = %+v, %v", res, err)
	}
	text := res.Content[0].Text
	if strings.Contains(text, "ignored/") {
		t.Fatalf("ignored directory searched: %q", text)
	}
	if !strings.Contains(text, "kept.txt") || !strings.Contains(text, ".env") {
		t.Fatalf("hidden or kept file missing: %q", text)
	}
}

func TestGrepRipgrepPatternAndErrors(t *testing.T) {
	env, byName, _ := setupRg(t)
	writeFile(t, env.WorkspaceRoot, "dash.txt", "-needle\n")

	// A pattern starting with "-" is a pattern, not a flag.
	res, err := run(t, byName["grep"], env, map[string]any{"pattern": "-needle", "output_mode": "content"})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].Text, "dash.txt:1:-needle") {
		t.Fatalf("dash pattern = %+v, %v", res, err)
	}

	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "("})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "invalid pattern") {
		t.Fatalf("invalid pattern = %+v", res)
	}

	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "absent", "output_mode": "content"})
	if res.IsError || res.Content[0].Text != "No matches." {
		t.Fatalf("no matches = %+v", res)
	}
}

func TestGrepRipgrepSingleFileAndWindow(t *testing.T) {
	env, byName, _ := setupRg(t)
	writeFile(t, env.WorkspaceRoot, "src/a.go", "alpha\nneedle\nomega\n")
	writeFile(t, env.WorkspaceRoot, "b.txt", "needle\n")
	writeFile(t, env.WorkspaceRoot, "c.txt", "needle\n")

	res, err := run(t, byName["grep"], env, map[string]any{
		"pattern": "needle", "path": "src/a.go", "output_mode": "count",
	})
	if err != nil || res.IsError || res.Content[0].Text != "src/a.go:1" {
		t.Fatalf("single-file count = %+v, %v", res, err)
	}
	res, _ = run(t, byName["grep"], env, map[string]any{
		"pattern": "needle", "path": "src/a.go", "output_mode": "content",
	})
	if res.IsError || res.Content[0].Text != "src/a.go:2:needle" {
		t.Fatalf("single-file content = %+v", res)
	}

	// Window applies to the sorted file list, across engines.
	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "needle", "head_limit": 2, "offset": 1})
	if res.IsError {
		t.Fatalf("window = %+v", res)
	}
	lines := strings.Split(res.Content[0].Text, "\n")
	if len(lines) != 2 || lines[0] != "c.txt" || lines[1] != "src/a.go" {
		t.Fatalf("window = %q", res.Content[0].Text)
	}
}

func TestGrepRipgrepInstallsOneBinary(t *testing.T) {
	env, byName, bin := setupRg(t)
	writeFile(t, env.WorkspaceRoot, "a.txt", "needle\n")
	for i := 0; i < 2; i++ {
		if res, _ := run(t, byName["grep"], env, map[string]any{"pattern": "needle"}); res.IsError {
			t.Fatalf("search %d = %+v", i, res)
		}
	}
	entries, err := os.ReadDir(bin)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "rg-16.0.0") {
		t.Fatalf("bin dir = %v", entries)
	}
}
