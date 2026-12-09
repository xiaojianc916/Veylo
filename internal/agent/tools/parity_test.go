package tools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tasks"
	"veylo/internal/agent/tool"
)

func TestReadWindowAndUnchangedStub(t *testing.T) {
	env, byName := setup(t)
	var b strings.Builder
	for i := 1; i <= 2005; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(env.WorkspaceRoot, "big.txt"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	env.ReadStates = tool.NewReadState()
	res, err := run(t, byName["read"], env, map[string]any{"file_path": "big.txt"})
	if err != nil || res.IsError {
		t.Fatalf("read = %+v, %v", res, err)
	}
	text := res.Content[0].Text
	if !strings.Contains(text, "1\tline 1") || !strings.Contains(text, "2000\tline 2000") {
		t.Fatalf("window missing bounds:\n%s", text)
	}
	if strings.Contains(text, "2001\tline 2001") {
		t.Fatal("default limit read past 2000 lines")
	}
	var display struct {
		Partial bool `json:"partial"`
	}
	if err := json.Unmarshal(res.Display, &display); err != nil || !display.Partial {
		t.Fatalf("truncated read not marked partial: %s (%v)", res.Display, err)
	}
	// A complete read of a small file is answered with the stub when repeated.
	if err := os.WriteFile(filepath.Join(env.WorkspaceRoot, "small.txt"), []byte("only line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, byName["read"], env, map[string]any{"file_path": "small.txt"}); err != nil {
		t.Fatal(err)
	}
	res, _ = run(t, byName["read"], env, map[string]any{"file_path": "small.txt"})
	if !strings.Contains(res.Content[0].Text, "Wasted call") {
		t.Fatalf("repeat read = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["read"], env, map[string]any{"file_path": "big.txt", "offset": 2001, "limit": 5})
	if !strings.Contains(res.Content[0].Text, "2001\tline 2001") {
		t.Fatalf("offset read = %q", res.Content[0].Text)
	}
}

func TestReadEmptyMissingAndBinary(t *testing.T) {
	env, byName := setup(t)
	if err := os.WriteFile(filepath.Join(env.WorkspaceRoot, "empty.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ := run(t, byName["read"], env, map[string]any{"file_path": "empty.txt"})
	if !strings.Contains(res.Content[0].Text, "contents are empty") {
		t.Fatalf("empty read = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["read"], env, map[string]any{"file_path": "notes.md"})
	if !strings.Contains(res.Content[0].Text, "does not exist") {
		t.Fatalf("missing read = %q", res.Content[0].Text)
	}
	_ = os.WriteFile(filepath.Join(env.WorkspaceRoot, "notes.txt"), []byte("x"), 0o644)
	res, _ = run(t, byName["read"], env, map[string]any{"file_path": "notes.md"})
	if !strings.Contains(res.Content[0].Text, "Did you mean notes.txt") {
		t.Fatalf("suggestion = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["read"], env, map[string]any{"file_path": "app.exe"})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "binary") {
		t.Fatalf("binary read = %+v", res)
	}
}

func TestWriteRequiresReadAndPreservesLineEndings(t *testing.T) {
	env, byName := setup(t)
	env.ReadStates = tool.NewReadState()
	path := filepath.Join(env.WorkspaceRoot, "crlf.txt")
	if err := os.WriteFile(path, []byte("one\r\ntwo\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ := run(t, byName["write"], env, map[string]any{"file_path": "crlf.txt", "content": "three\n"})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "has not been read") {
		t.Fatalf("write without read = %+v", res)
	}
	if _, err := run(t, byName["read"], env, map[string]any{"file_path": "crlf.txt"}); err != nil {
		t.Fatal(err)
	}
	res, err := run(t, byName["write"], env, map[string]any{"file_path": "crlf.txt", "content": "three\nfour\n"})
	if err != nil || res.IsError {
		t.Fatalf("write = %+v, %v", res, err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "three\r\nfour\r\n" {
		t.Fatalf("line endings not preserved: %q", data)
	}
	if len(res.Display) == 0 || !strings.Contains(string(res.Display), `"kind":"diff"`) {
		t.Fatalf("display = %s", res.Display)
	}
}

func TestEditFuzzyAndReplaceAll(t *testing.T) {
	env, byName := setup(t)
	env.ReadStates = tool.NewReadState()
	path := filepath.Join(env.WorkspaceRoot, "block.go")
	content := "func f() {\n    if x {\n        return 1\n    }\n}\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, byName["read"], env, map[string]any{"file_path": "block.go"}); err != nil {
		t.Fatal(err)
	}
	// The model pasted the block with different indentation.
	res, err := run(t, byName["edit"], env, map[string]any{
		"file_path":  "block.go",
		"old_string": "if x {\nreturn 1\n}",
		"new_string": "if y {\nreturn 2\n}",
	})
	if err != nil || res.IsError {
		t.Fatalf("indent edit = %+v, %v", res, err)
	}
	updated, _ := os.ReadFile(path)
	if !strings.Contains(string(updated), "if y {") || !strings.Contains(string(updated), "return 2") {
		t.Fatalf("content = %q", updated)
	}

	// Read-number prefixes are stripped before matching.
	if _, err := run(t, byName["read"], env, map[string]any{"file_path": "block.go"}); err != nil {
		t.Fatal(err)
	}
	res, _ = run(t, byName["edit"], env, map[string]any{
		"file_path": "block.go", "old_string": "1\tpackage placeholder\n", "new_string": "x",
	})
	if !res.IsError {
		t.Fatalf("missing edit = %+v", res)
	}

	// replace_all applies to every occurrence.
	_ = os.WriteFile(filepath.Join(env.WorkspaceRoot, "many.txt"), []byte("x x x\n"), 0o644)
	_, _ = run(t, byName["read"], env, map[string]any{"file_path": "many.txt"})
	res, _ = run(t, byName["edit"], env, map[string]any{
		"file_path": "many.txt", "old_string": "x", "new_string": "y", "replace_all": true,
	})
	if res.IsError {
		t.Fatalf("replace_all = %+v", res)
	}
	data, _ := os.ReadFile(filepath.Join(env.WorkspaceRoot, "many.txt"))
	if string(data) != "y y y\n" {
		t.Fatalf("replace_all content = %q", data)
	}
}

func TestEditDetectsStaleFile(t *testing.T) {
	env, byName := setup(t)
	env.ReadStates = tool.NewReadState()
	path := filepath.Join(env.WorkspaceRoot, "stale.txt")
	_ = os.WriteFile(path, []byte("before\n"), 0o644)
	if _, err := run(t, byName["read"], env, map[string]any{"file_path": "stale.txt"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	_ = os.WriteFile(path, []byte("changed elsewhere\n"), 0o644)
	res, _ := run(t, byName["edit"], env, map[string]any{
		"file_path": "stale.txt", "old_string": "changed", "new_string": "new",
	})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "modified since read") {
		t.Fatalf("stale edit = %+v", res)
	}
}

func TestApplyPatchAddUpdateMoveDelete(t *testing.T) {
	env, byName := setup(t)
	if _, err := run(t, byName["apply_patch"], env, map[string]any{"patch_text": `*** Begin Patch
*** Add File: src/a.txt
+one
+two
*** End Patch`}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(env.WorkspaceRoot, "src", "a.txt"))
	if string(data) != "one\ntwo\n" {
		t.Fatalf("add content = %q", data)
	}
	res, _ := run(t, byName["apply_patch"], env, map[string]any{"patch_text": `*** Begin Patch
*** Update File: src/a.txt
@@
 one
-two
+three
*** End Patch`})
	if res.IsError {
		t.Fatalf("update = %+v", res)
	}
	data, _ = os.ReadFile(filepath.Join(env.WorkspaceRoot, "src", "a.txt"))
	if string(data) != "one\nthree\n" {
		t.Fatalf("update content = %q", data)
	}
	res, _ = run(t, byName["apply_patch"], env, map[string]any{"patch_text": `*** Begin Patch
*** Update File: src/a.txt
*** Move to: src/b.txt
@@
 one
-three
+three!
*** End Patch`})
	if res.IsError {
		t.Fatalf("move = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(env.WorkspaceRoot, "src", "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("source still exists: %v", err)
	}
	data, _ = os.ReadFile(filepath.Join(env.WorkspaceRoot, "src", "b.txt"))
	if string(data) != "one\nthree!\n" {
		t.Fatalf("move content = %q", data)
	}
	res, _ = run(t, byName["apply_patch"], env, map[string]any{"patch_text": `*** Begin Patch
*** Delete File: src/b.txt
*** End Patch`})
	if res.IsError {
		t.Fatalf("delete = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(env.WorkspaceRoot, "src", "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("deleted file exists: %v", err)
	}
}

func TestApplyPatchVerifiesBeforeWriting(t *testing.T) {
	env, byName := setup(t)
	res, _ := run(t, byName["apply_patch"], env, map[string]any{"patch_text": `*** Begin Patch
*** Update File: missing.txt
@@
-a
+b
*** End Patch`})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "File not found") {
		t.Fatalf("missing update = %+v", res)
	}
	// A failed hunk in the second section must not leave the first one applied.
	_ = os.WriteFile(filepath.Join(env.WorkspaceRoot, "first.txt"), []byte("a\n"), 0o644)
	res, _ = run(t, byName["apply_patch"], env, map[string]any{"patch_text": `*** Begin Patch
*** Update File: first.txt
@@
-a
+b
*** Update File: missing.txt
@@
-a
+b
*** End Patch`})
	if !res.IsError {
		t.Fatalf("partial patch = %+v", res)
	}
	data, _ := os.ReadFile(filepath.Join(env.WorkspaceRoot, "first.txt"))
	if string(data) != "a\n" {
		t.Fatalf("first file changed by a rejected patch: %q", data)
	}
}

func TestGrepModesAndContext(t *testing.T) {
	env, byName := setup(t)
	_ = os.MkdirAll(filepath.Join(env.WorkspaceRoot, "src"), 0o755)
	_ = os.WriteFile(filepath.Join(env.WorkspaceRoot, "src", "a.go"), []byte("alpha\nneedle\nomega\n"), 0o644)
	_ = os.WriteFile(filepath.Join(env.WorkspaceRoot, "src", "b.txt"), []byte("needle\n"), 0o644)

	res, _ := run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src"})
	if !strings.Contains(res.Content[0].Text, "src/a.go") || !strings.Contains(res.Content[0].Text, "src/b.txt") {
		t.Fatalf("files mode = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src", "output_mode": "content", "context": 1})
	if !strings.Contains(res.Content[0].Text, "alpha") || !strings.Contains(res.Content[0].Text, "omega") {
		t.Fatalf("context mode = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src", "output_mode": "count"})
	if !strings.Contains(res.Content[0].Text, "src/a.go:1") {
		t.Fatalf("count mode = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "NEEDLE", "path": "src", "-i": true, "output_mode": "files_with_matches"})
	if len(res.Content) == 0 || !strings.Contains(res.Content[0].Text, "src/a.go") {
		t.Fatalf("case-insensitive = %v", res.Content)
	}
	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "alpha.ne", "path": "src", "multiline": true, "output_mode": "content"})
	if !strings.Contains(res.Content[0].Text, "a.go:1") {
		t.Fatalf("multiline = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src", "type": "go", "output_mode": "files_with_matches"})
	if strings.Contains(res.Content[0].Text, "b.txt") {
		t.Fatalf("type filter = %q", res.Content[0].Text)
	}
}

func TestGlobBraceAndLimit(t *testing.T) {
	env, byName := setup(t)
	_ = os.MkdirAll(filepath.Join(env.WorkspaceRoot, "src"), 0o755)
	_ = os.WriteFile(filepath.Join(env.WorkspaceRoot, "src", "a.ts"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(env.WorkspaceRoot, "src", "b.tsx"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(env.WorkspaceRoot, "src", "c.js"), []byte("x"), 0o644)
	res, _ := run(t, byName["glob"], env, map[string]any{"pattern": "src/*.{ts,tsx}"})
	text := res.Content[0].Text
	if !strings.Contains(text, "src/a.ts") || !strings.Contains(text, "src/b.tsx") || strings.Contains(text, "c.js") {
		t.Fatalf("brace glob = %q", text)
	}
}

func TestShellBackgroundAndTaskOutput(t *testing.T) {
	env, byName := setup(t)
	env.Tasks = tasks.New(t.TempDir())
	command := "sleep 0.3; echo done-bg"
	dialect := "posix"
	if runtime.GOOS == "windows" {
		command = "Start-Sleep -Milliseconds 300; Write-Output done-bg"
		dialect = "powershell"
	}
	res, err := run(t, byName["shell"], env, map[string]any{
		"command": command, "dialect": dialect, "run_in_background": true,
	})
	if err != nil || res.IsError {
		t.Fatalf("background shell = %+v, %v", res, err)
	}
	match := regexp.MustCompile(`Task ID: (\S+)`).FindStringSubmatch(res.Content[0].Text)
	if len(match) < 2 {
		t.Fatalf("no task id in %q", res.Content[0].Text)
	}
	out, err := run(t, byName["task_output"], env, map[string]any{"task_id": match[1], "block": true, "timeout": 5000})
	if err != nil || out.IsError {
		t.Fatalf("task output = %+v, %v", out, err)
	}
	if !strings.Contains(out.Content[0].Text, "done-bg") || !strings.Contains(out.Content[0].Text, "completed") {
		t.Fatalf("output = %q", out.Content[0].Text)
	}
}

func TestShellForegroundExitCode(t *testing.T) {
	env, byName := setup(t)
	command := "exit 3"
	dialect := "posix"
	if runtime.GOOS == "windows" {
		command = "exit 3"
		dialect = "cmd"
	}
	res, err := run(t, byName["shell"], env, map[string]any{"command": command, "dialect": dialect})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Content[0].Text, "[exit 3]") {
		t.Fatalf("exit code = %+v", res)
	}
}

func TestTodoReadAndPlanModeTools(t *testing.T) {
	env, byName := setup(t)
	mode := "ask"
	env.Todos = func() []core.TodoItem {
		return []core.TodoItem{
			{Content: "first", Status: core.TodoCompleted},
			{Content: "second", Status: core.TodoInProgress},
		}
	}
	env.CurrentMode = func() string { return mode }
	env.SetMode = func(next string) error { mode = next; return nil }
	res, _ := run(t, byName["todo_read"], env, map[string]any{})
	if !strings.Contains(res.Content[0].Text, "[x] first") || !strings.Contains(res.Content[0].Text, "[~] second") {
		t.Fatalf("todo read = %q", res.Content[0].Text)
	}
	res, _ = run(t, byName["enter_plan_mode"], env, map[string]any{})
	if res.IsError || mode != "plan" {
		t.Fatalf("enter plan = %+v mode=%q", res, mode)
	}
	res, _ = run(t, byName["exit_plan_mode"], env, map[string]any{"mode": "autoedit"})
	if res.IsError || mode != "autoedit" {
		t.Fatalf("exit plan = %+v mode=%q", res, mode)
	}
}

func TestTaskStop(t *testing.T) {
	env, byName := setup(t)
	env.Tasks = tasks.New(t.TempDir())
	command := "sleep 5"
	dialect := "posix"
	if runtime.GOOS == "windows" {
		command = "Start-Sleep -Seconds 5"
		dialect = "powershell"
	}
	res, _ := run(t, byName["shell"], env, map[string]any{
		"command": command, "dialect": dialect, "run_in_background": true,
	})
	match := regexp.MustCompile(`Task ID: (\S+)`).FindStringSubmatch(res.Content[0].Text)
	if len(match) < 2 {
		t.Fatalf("no task id in %q", res.Content[0].Text)
	}
	stop, _ := run(t, byName["task_stop"], env, map[string]any{"task_id": match[1]})
	if stop.IsError {
		t.Fatalf("stop = %+v", stop)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if task, ok := env.Tasks.Get(match[1]); ok && task.Done() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("task did not stop")
}

func TestReadImageStoresBlobAndReturnsPart(t *testing.T) {
	env, byName := setup(t)
	env.Session = "sess"
	mem := store.NewMemory()
	env.Blobs = mem.Blobs()
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13}
	if err := os.WriteFile(filepath.Join(env.WorkspaceRoot, "shot.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := run(t, byName["read"], env, map[string]any{"file_path": "shot.png"})
	if err != nil || res.IsError {
		t.Fatalf("read image = %+v, %v", res, err)
	}
	var image *core.Part
	for i := range res.Content {
		if res.Content[i].Kind == core.PartImage {
			image = &res.Content[i]
		}
	}
	if image == nil || image.MIME != "image/png" || image.BlobHash == "" {
		t.Fatalf("image part = %+v", res.Content)
	}
	reader, err := env.Blobs.Open(context.Background(), image.BlobHash)
	if err != nil {
		t.Fatalf("blob missing: %v", err)
	}
	reader.Close()
}

func TestReadPDFReturnsFilePart(t *testing.T) {
	env, byName := setup(t)
	env.Session = "sess"
	mem := store.NewMemory()
	env.Blobs = mem.Blobs()
	pdf := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n")
	if err := os.WriteFile(filepath.Join(env.WorkspaceRoot, "doc.pdf"), pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := run(t, byName["read"], env, map[string]any{"file_path": "doc.pdf"})
	if err != nil || res.IsError {
		t.Fatalf("read pdf = %+v, %v", res, err)
	}
	found := false
	for _, part := range res.Content {
		if part.Kind == core.PartFile && part.MIME == "application/pdf" && part.BlobHash != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("pdf part = %+v", res.Content)
	}
}
