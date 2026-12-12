package agentbench

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fileToolCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "tools-fs.read-window", Category: "tools-fs", Ref: RefBoth,
			Title: "Read 的 offset/limit 与行号", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				var b strings.Builder
				for i := 1; i <= 100; i++ {
					fmt.Fprintf(&b, "line%d\n", i)
				}
				writeWorkspaceFile(t, f.root, "many.txt", b.String())
				res := f.call("builtin/fs/read", map[string]any{"file_path": "many.txt", "offset": 10, "limit": 5})
				require(t, !res.IsError, "read failed: %s", resultText(res))
				text := resultText(res)
				requireContains(t, text, "10\tline10")
				requireContains(t, text, "14\tline14")
				requireNotContains(t, text, "15\tline15")
				var display struct {
					Kind      string `json:"kind"`
					StartLine int    `json:"startLine"`
					EndLine   int    `json:"endLine"`
					Total     int    `json:"totalLines"`
				}
				if err := json.Unmarshal(res.Display, &display); err != nil {
					failCase("read display: %v", err)
				}
				requireEq(t, display.Kind, "read")
				requireEq(t, display.StartLine, 10)
				requireEq(t, display.EndLine, 14)
				requireEq(t, display.Total, 100)
				return "lines 10-14 of 100, display carries the range"
			},
		},
		{
			ID: "tools-fs.read-unchanged", Category: "tools-fs", Ref: RefZCode,
			Title: "重复读返回未变更提示", Weight: 1,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "same.txt", "alpha\nbeta\n")
				first := f.call("builtin/fs/read", map[string]any{"file_path": "same.txt"})
				require(t, !first.IsError, "first read failed: %s", resultText(first))
				second := f.call("builtin/fs/read", map[string]any{"file_path": "same.txt"})
				require(t, !second.IsError, "second read failed: %s", resultText(second))
				requireContains(t, resultText(second), "Wasted call")
				third := f.call("builtin/fs/read", map[string]any{"file_path": "same.txt", "limit": 1})
				requireContains(t, resultText(third), "1\talpha")
				return "identical repeat collapses to a stub; a different window reads again"
			},
		},
		{
			ID: "tools-fs.read-errors", Category: "tools-fs", Ref: RefBoth,
			Title: "缺失/空/目录/二进制与相近文件名", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "config.yaml", "a: 1\n")
				writeWorkspaceFile(t, f.root, "empty.txt", "")
				if err := os.MkdirAll(filepath.Join(f.root, "adir"), 0o755); err != nil {
					failCase("%v", err)
				}
				if err := os.WriteFile(filepath.Join(f.root, "blob.bin"), []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
					failCase("%v", err)
				}
				missing := f.call("builtin/fs/read", map[string]any{"file_path": "confg.yaml"})
				require(t, missing.IsError, "missing file read should fail")
				requireContains(t, resultText(missing), "does not exist")
				requireContains(t, resultText(missing), "Did you mean")
				empty := f.call("builtin/fs/read", map[string]any{"file_path": "empty.txt"})
				requireContains(t, resultText(empty), "contents are empty")
				dir := f.call("builtin/fs/read", map[string]any{"file_path": "adir"})
				requireContains(t, resultText(dir), "is a directory")
				binary := f.call("builtin/fs/read", map[string]any{"file_path": "blob.bin"})
				requireContains(t, resultText(binary), "cannot read binary files")
				return "four distinct, actionable read errors"
			},
		},
		{
			ID: "tools-fs.write-create", Category: "tools-fs", Ref: RefBoth,
			Title: "Write 创建新文件", Weight: 1,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				res := f.call("builtin/fs/write", map[string]any{"file_path": "new/dir/file.txt", "content": "hello"})
				require(t, !res.IsError, "write failed: %s", resultText(res))
				requireEq(t, mustReadWorkspaceFile(t, f.root, "new/dir/file.txt"), "hello")
				requireContains(t, resultText(res), "created successfully")
				return "nested path created atomically"
			},
		},
		{
			ID: "tools-fs.write-read-before", Category: "tools-fs", Ref: RefBoth,
			Title: "覆盖前必须读过文件", Weight: 3,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "existing.txt", "old\n")
				res := f.call("builtin/fs/write", map[string]any{"file_path": "existing.txt", "content": "new\n"})
				require(t, res.IsError, "overwriting an unread file must fail")
				requireContains(t, resultText(res), "has not been read")
				requireEq(t, mustReadWorkspaceFile(t, f.root, "existing.txt"), "old\n")
				_ = f.call("builtin/fs/read", map[string]any{"file_path": "existing.txt"})
				again := f.call("builtin/fs/write", map[string]any{"file_path": "existing.txt", "content": "new\n"})
				require(t, !again.IsError, "write after read failed: %s", resultText(again))
				requireEq(t, mustReadWorkspaceFile(t, f.root, "existing.txt"), "new\n")
				return "unread overwrite rejected, read-then-write succeeds"
			},
		},
		{
			ID: "tools-fs.write-stale", Category: "tools-fs", Ref: RefZCode,
			Title: "读取后外部修改会被 stale 检测拒绝", Weight: 3,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "live.txt", "one\n")
				_ = f.call("builtin/fs/read", map[string]any{"file_path": "live.txt"})
				writeWorkspaceFile(t, f.root, "live.txt", "changed externally\n")
				res := f.call("builtin/fs/write", map[string]any{"file_path": "live.txt", "content": "mine\n"})
				require(t, res.IsError, "stale write should be rejected")
				requireContains(t, resultText(res), "modified since read")
				_ = f.call("builtin/fs/read", map[string]any{"file_path": "live.txt"})
				ok := f.call("builtin/fs/write", map[string]any{"file_path": "live.txt", "content": "mine\n"})
				require(t, !ok.IsError, "re-read then write failed: %s", resultText(ok))
				return "stale detection blocks a lost update; a re-read clears it"
			},
		},
		{
			ID: "tools-fs.write-encoding", Category: "tools-fs", Ref: RefZCode,
			Title: "写入保持 BOM 与 CRLF", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				original := append([]byte{0xEF, 0xBB, 0xBF}, []byte("one\r\ntwo\r\n")...)
				abs := filepath.Join(f.root, "crlf.txt")
				if err := os.WriteFile(abs, original, 0o644); err != nil {
					failCase("%v", err)
				}
				_ = f.call("builtin/fs/read", map[string]any{"file_path": "crlf.txt"})
				res := f.call("builtin/fs/write", map[string]any{"file_path": "crlf.txt", "content": "three\nfour\n"})
				require(t, !res.IsError, "write failed: %s", resultText(res))
				got, err := os.ReadFile(abs)
				if err != nil {
					failCase("%v", err)
				}
				require(t, len(got) >= 3 && got[0] == 0xEF && got[1] == 0xBB && got[2] == 0xBF, "UTF-8 BOM was dropped")
				requireContains(t, string(got), "three\r\nfour\r\n")
				return "BOM preserved and LF content written with the file's CRLF"
			},
		},
		{
			ID: "tools-fs.edit-exact", Category: "tools-fs", Ref: RefBoth,
			Title: "精确 edit 与 diff display", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "code.go", "package a\n\nfunc f() {\n\treturn\n}\n")
				_ = f.call("builtin/fs/read", map[string]any{"file_path": "code.go"})
				res := f.call("builtin/fs/edit", map[string]any{
					"file_path": "code.go", "old_string": "\treturn", "new_string": "\treturn // done",
				})
				require(t, !res.IsError, "edit failed: %s", resultText(res))
				requireContains(t, mustReadWorkspaceFile(t, f.root, "code.go"), "return // done")
				var doc struct {
					Kind      string `json:"kind"`
					Additions int    `json:"additions"`
					Deletions int    `json:"deletions"`
				}
				if err := json.Unmarshal(res.Display, &doc); err != nil {
					failCase("diff display: %v", err)
				}
				requireEq(t, doc.Kind, "diff")
				requireEq(t, doc.Additions, 1)
				requireEq(t, doc.Deletions, 1)
				return "unique exact replacement plus a one-line diff document"
			},
		},
		{
			ID: "tools-fs.edit-fuzzy", Category: "tools-fs", Ref: RefZCode,
			Title: "缩进漂移的模糊匹配", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "indented.go", "func f() {\n    x = 1\n}\n")
				_ = f.call("builtin/fs/read", map[string]any{"file_path": "indented.go"})
				res := f.call("builtin/fs/edit", map[string]any{
					"file_path": "indented.go", "old_string": "x = 1", "new_string": "y = 2",
				})
				require(t, !res.IsError, "fuzzy edit failed: %s", resultText(res))
				requireContains(t, mustReadWorkspaceFile(t, f.root, "indented.go"), "y = 2")
				return "line-trimmed matcher repaired an indentation mismatch"
			},
		},
		{
			ID: "tools-fs.edit-ambiguous", Category: "tools-fs", Ref: RefBoth,
			Title: "多处匹配拒绝猜测", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "dup.txt", "same\nsame\n")
				_ = f.call("builtin/fs/read", map[string]any{"file_path": "dup.txt"})
				res := f.call("builtin/fs/edit", map[string]any{
					"file_path": "dup.txt", "old_string": "same", "new_string": "other",
				})
				require(t, res.IsError, "ambiguous edit must fail")
				requireContains(t, resultText(res), "not unique")
				all := f.call("builtin/fs/edit", map[string]any{
					"file_path": "dup.txt", "old_string": "same", "new_string": "other", "replace_all": true,
				})
				require(t, !all.IsError, "replace_all failed: %s", resultText(all))
				requireEq(t, mustReadWorkspaceFile(t, f.root, "dup.txt"), "other\nother\n")
				return "unique match refused; replace_all replaces both"
			},
		},
		{
			ID: "tools-fs.patch", Category: "tools-fs", Ref: RefZCode,
			Title: "apply_patch 的 Add/Update 与预检", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "existing.txt", "old\n")
				patch := "*** Begin Patch\n*** Add File: added.txt\n+alpha\n+beta\n*** Update File: existing.txt\n@@\n-old\n+new\n*** End Patch"
				res := f.call("builtin/fs/apply_patch", map[string]any{"patch_text": patch})
				require(t, !res.IsError, "patch failed: %s", resultText(res))
				requireEq(t, mustReadWorkspaceFile(t, f.root, "added.txt"), "alpha\nbeta\n")
				requireEq(t, mustReadWorkspaceFile(t, f.root, "existing.txt"), "new\n")
				bad := "*** Begin Patch\n*** Update File: existing.txt\n@@\n-missing\n+oops\n*** End Patch"
				rejected := f.call("builtin/fs/apply_patch", map[string]any{"patch_text": bad})
				require(t, rejected.IsError, "patch with wrong context must fail")
				requireEq(t, mustReadWorkspaceFile(t, f.root, "existing.txt"), "new\n")
				return "add+update applied; failed context check wrote nothing"
			},
		},
	}
}

func searchToolCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "tools-search.glob-order", Category: "tools-search", Ref: RefBoth,
			Title: "Glob 的 brace 模式与 mtime 排序", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "a.go", "package a")
				writeWorkspaceFile(t, f.root, "b.ts", "export {}")
				writeWorkspaceFile(t, f.root, "sub/c.go", "package c")
				now := time.Now()
				_ = os.Chtimes(filepath.Join(f.root, "a.go"), now.Add(-3*time.Hour), now.Add(-3*time.Hour))
				_ = os.Chtimes(filepath.Join(f.root, "sub/c.go"), now.Add(-2*time.Hour), now.Add(-2*time.Hour))
				_ = os.Chtimes(filepath.Join(f.root, "b.ts"), now.Add(-1*time.Hour), now.Add(-1*time.Hour))
				res := f.call("builtin/fs/glob", map[string]any{"pattern": "**/*.{go,ts}"})
				require(t, !res.IsError, "glob failed: %s", resultText(res))
				lines := strings.Split(strings.TrimSpace(resultText(res)), "\n")
				requireEq(t, len(lines), 3)
				requireEq(t, lines[0], "b.ts")
				requireEq(t, lines[1], "sub/c.go")
				requireEq(t, lines[2], "a.go")
				none := f.call("builtin/fs/glob", map[string]any{"pattern": "**/*.md"})
				requireContains(t, resultText(none), "No files found")
				return "brace pattern matched both extensions, newest first"
			},
		},
		{
			ID: "tools-search.grep-modes", Category: "tools-search", Ref: RefZCode,
			Title: "Grep 的 content/count/context/limit", Weight: 3,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "one.txt", "header\nneedle here\nnext line\ntail\n")
				writeWorkspaceFile(t, f.root, "two.txt", "needle twice\nneedle again\n")
				content := f.call("builtin/fs/grep", map[string]any{
					"pattern": "needle", "output_mode": "content", "context": 1,
				})
				require(t, !content.IsError, "grep content failed: %s", resultText(content))
				text := resultText(content)
				requireContains(t, text, "one.txt:2:needle here")
				requireContains(t, text, "one.txt-1-header")
				requireContains(t, text, "one.txt-3-next line")
				requireContains(t, text, "--")
				count := f.call("builtin/fs/grep", map[string]any{"pattern": "needle", "output_mode": "count"})
				requireContains(t, resultText(count), "one.txt:1")
				requireContains(t, resultText(count), "two.txt:2")
				files := f.call("builtin/fs/grep", map[string]any{"pattern": "needle"})
				requireEq(t, strings.TrimSpace(resultText(files)), "one.txt\ntwo.txt")
				limited := f.call("builtin/fs/grep", map[string]any{
					"pattern": "needle", "output_mode": "count", "head_limit": 1,
				})
				requireEq(t, len(strings.Split(strings.TrimSpace(resultText(limited)), "\n")), 1)
				return "content with context, per-file counts, files list and head_limit window"
			},
		},
		{
			ID: "tools-search.grep-type-multiline", Category: "tools-search", Ref: RefZCode,
			Title: "Grep 的 type 过滤与跨行模式", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				writeWorkspaceFile(t, f.root, "app.go", "func f() {}\n")
				writeWorkspaceFile(t, f.root, "app.ts", "function f() {}\n")
				writeWorkspaceFile(t, f.root, "pair.txt", "foo\nbar\n")
				typed := f.call("builtin/fs/grep", map[string]any{
					"pattern": "f\\(", "output_mode": "files_with_matches", "type": "go",
				})
				requireEq(t, strings.TrimSpace(resultText(typed)), "app.go")
				multi := f.call("builtin/fs/grep", map[string]any{
					"pattern": "foo\\nbar", "output_mode": "files_with_matches", "multiline": true,
				})
				requireContains(t, resultText(multi), "pair.txt")
				return "type=go excluded TypeScript; multiline matched across the newline"
			},
		},
	}
}

// shCommand builds a command for the host's default dialect.
func shCommand(kind string) string {
	windows := runtime.GOOS == "windows"
	switch kind {
	case "echo":
		if windows {
			return "Write-Output 'veylo-shell'"
		}
		return "printf 'veylo-shell\\n'"
	case "sleep":
		if windows {
			return "Start-Sleep -Seconds 5"
		}
		return "sleep 5"
	case "exit3":
		if windows {
			return "exit 3"
		}
		return "exit 3"
	case "big":
		if windows {
			return "Write-Output ('x' * 40000)"
		}
		return "head -c 40000 /dev/zero | tr '\\0' 'x'"
	}
	return ""
}

func shellToolCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "tools-shell.exit-code", Category: "tools-shell", Ref: RefBoth,
			Title: "Shell 输出与退出码", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				ok := f.call("builtin/tools/shell", map[string]any{"command": shCommand("echo")})
				require(t, !ok.IsError, "echo failed: %s", resultText(ok))
				requireContains(t, resultText(ok), "[exit 0]")
				requireContains(t, resultText(ok), "veylo-shell")
				fail := f.call("builtin/tools/shell", map[string]any{"command": shCommand("exit3")})
				require(t, fail.IsError, "a non-zero exit must be an error result")
				requireContains(t, resultText(fail), "[exit 3]")
				return "stdout captured with [exit 0]; exit 3 surfaced as an error"
			},
		},
		{
			ID: "tools-shell.timeout", Category: "tools-shell", Ref: RefBoth,
			Title: "Shell 超时终止", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				start := time.Now()
				res := f.call("builtin/tools/shell", map[string]any{
					"command": shCommand("sleep"), "timeout": 250,
				})
				elapsed := time.Since(start)
				require(t, res.IsError, "timed-out command must be an error")
				requireContains(t, resultText(res), "timed out after 250 ms")
				require(t, elapsed < 4*time.Second, "timeout took %s", elapsed)
				return fmt.Sprintf("killed after 250 ms (total %s)", elapsed.Truncate(time.Millisecond))
			},
		},
		{
			ID: "tools-shell.background", Category: "tools-shell", Ref: RefZCode,
			Title: "后台命令、输出读取与终止", Weight: 3,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				started := f.call("builtin/tools/shell", map[string]any{
					"command": shCommand("sleep"), "run_in_background": true,
				})
				require(t, !started.IsError, "background start failed: %s", resultText(started))
				requireContains(t, resultText(started), "running in the background")
				tasks := f.tasks.List("")
				requireEq(t, len(tasks), 1)
				taskID := tasks[0].ID
				output := f.call("builtin/agent/task_output", map[string]any{"task_id": taskID})
				require(t, !output.IsError, "task output failed: %s", resultText(output))
				requireContains(t, resultText(output), "running")
				stop := f.call("builtin/agent/task_stop", map[string]any{"task_id": taskID})
				require(t, !stop.IsError, "task stop failed: %s", resultText(stop))
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					if task, ok := f.tasks.Get(taskID); ok && task.Done() {
						// The status may be cancelled or failed: the killed
						// process's wait goroutine can win the race against
						// Stop's cancellation record. Either way the task is
						// terminal and the process tree is gone.
						return "background task stopped; terminal status " + string(task.Status)
					}
					time.Sleep(20 * time.Millisecond)
				}
				task, _ := f.tasks.Get(taskID)
				failCase("task did not reach a terminal state after Stop: %+v", task)
				return ""
			},
		},
		{
			ID: "tools-shell.output-cap", Category: "tools-shell", Ref: RefZCode,
			Title: "超大输出不丢失，执行层落盘并预览", Weight: 1,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				res := f.call("builtin/tools/shell", map[string]any{"command": shCommand("big")})
				text := resultText(res)
				// The tool keeps the whole output now: the executor spills it to
				// a file and gives the model a head/tail preview plus the path.
				require(t, len(text) >= 40_000, "shell capture lost output: %d", len(text))
				return fmt.Sprintf("40000-byte output preserved (%d bytes); the executor spills oversized results", len(text))
			},
		},
	}
}

func webToolCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "tools-web.egress-guard", Category: "tools-web", Ref: RefZCode,
			Title: "私网/回环地址阻断", Weight: 3,
			Run: func(t *testing.T) string {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_, _ = w.Write([]byte("should not be reached"))
				}))
				defer server.Close()
				f := newFixture(t, fixtureOptions{})
				res := f.call("builtin/web/fetch", map[string]any{"url": server.URL})
				require(t, res.IsError, "fetch to loopback must be refused")
				requireContains(t, resultText(res), "refusing to fetch")
				return "loopback egress refused before any request"
			},
		},
		{
			ID: "tools-web.html-text-cache", Category: "tools-web", Ref: RefZCode,
			Title: "HTML 转文本与响应缓存", Weight: 2,
			Run: func(t *testing.T) string {
				var hits int
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					hits++
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = w.Write([]byte("<html><body><h1>Title</h1><p>Hello world</p><script>bad()</script></body></html>"))
				}))
				defer server.Close()
				f := newFixture(t, fixtureOptions{allowPrivate: true})
				first := f.call("builtin/web/fetch", map[string]any{"url": server.URL})
				require(t, !first.IsError, "fetch failed: %s", resultText(first))
				requireContains(t, resultText(first), "Hello world")
				requireContains(t, resultText(first), "Title")
				requireNotContains(t, resultText(first), "<h1>")
				second := f.call("builtin/web/fetch", map[string]any{"url": server.URL})
				requireContains(t, resultText(second), "Hello world")
				requireEq(t, hits, 1)
				return "tags stripped, script dropped, second fetch served from cache"
			},
		},
		{
			ID: "tools-web.redirect-limit", Category: "tools-web", Ref: RefZCode,
			Title: "重定向逐跳校验并限次", Weight: 2,
			Run: func(t *testing.T) string {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, "/again", http.StatusFound)
				}))
				defer server.Close()
				f := newFixture(t, fixtureOptions{allowPrivate: true})
				res := f.call("builtin/web/fetch", map[string]any{"url": server.URL})
				require(t, res.IsError, "redirect loop must fail")
				requireContains(t, resultText(res), "stopped after 5 redirects")
				return "redirect loop stopped at the hop limit"
			},
		},
		{
			ID: "tools-web.content-type", Category: "tools-web", Ref: RefZCode,
			Title: "非文本响应被拒绝", Weight: 1,
			Run: func(t *testing.T) string {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/octet-stream")
					_, _ = w.Write([]byte{0x00, 0x01})
				}))
				defer server.Close()
				f := newFixture(t, fixtureOptions{allowPrivate: true})
				res := f.call("builtin/web/fetch", map[string]any{"url": server.URL})
				require(t, res.IsError, "binary response must be refused")
				requireContains(t, resultText(res), "Unsupported content type")
				return "octet-stream refused; only text-bearing types pass"
			},
		},
	}
}
