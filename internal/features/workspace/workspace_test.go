package workspace_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"poietica/internal/base/db"
	"poietica/internal/contract"
	"poietica/internal/features/workspace"
)

func setup(t *testing.T) (*workspace.Module, string) {
	t.Helper()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(t.TempDir(), "w.db"), Migrations: workspace.Migrations(),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	root := t.TempDir()
	return workspace.New(workspace.Deps{DB: h.DB}), root
}

func TestOpenTrustAndList(t *testing.T) {
	m, root := setup(t)
	ctx := context.Background()
	ws, err := m.Open(ctx, root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if ws.Trusted {
		t.Fatal("new workspace is trusted")
	}
	if ws.Name != filepath.Base(root) {
		t.Fatalf("name = %q", ws.Name)
	}
	if err := m.SetTrusted(ctx, ws.ID, true); err != nil {
		t.Fatalf("SetTrusted: %v", err)
	}
	got, err := m.Get(ctx, ws.ID)
	if err != nil || !got.Trusted {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	// Reopening preserves trust.
	again, err := m.Open(ctx, root)
	if err != nil || !again.Trusted || again.ID != ws.ID {
		t.Fatalf("reopen = %+v, %v", again, err)
	}
	list, err := m.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	info, err := m.Workspace(ctx, ws.ID)
	if err != nil || info.Root != ws.Root || !info.Trusted {
		t.Fatalf("Workspace = %+v, %v", info, err)
	}
}

func TestEntriesAndPreview(t *testing.T) {
	m, root := setup(t)
	ctx := context.Background()
	_ = os.MkdirAll(filepath.Join(root, "src"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "src", "a.go"), []byte("package a\nfunc A() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "readme.md"), []byte("# hi\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(root, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "bin.dat"), []byte{0, 1, 2}, 0o644)

	entries, err := m.Entries(ctx, root, ".")
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %+v", entries)
	}
	if !entries[0].Dir || entries[0].Name != "src" {
		t.Fatalf("first = %+v", entries[0])
	}
	sub, err := m.Entries(ctx, root, "src")
	if err != nil || len(sub) != 1 || sub[0].Path != "src/a.go" {
		t.Fatalf("sub = %+v, %v", sub, err)
	}

	preview, err := m.PreviewFile(ctx, root, "src/a.go")
	if err != nil || preview.Binary || !strings.Contains(preview.Text, "package a") || preview.Lines != 3 {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	binary, err := m.PreviewFile(ctx, root, "bin.dat")
	if err != nil || !binary.Binary {
		t.Fatalf("binary = %+v, %v", binary, err)
	}
	if _, err := m.PreviewFile(ctx, root, "../escape.txt"); err == nil {
		t.Fatal("traversal path accepted")
	}
}

func TestPathGuard(t *testing.T) {
	m, root := setup(t)
	ctx := context.Background()
	ws, _ := m.Open(ctx, root)
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644)
	if ok, err := m.Inside(ctx, ws.ID, "a.txt"); err != nil || !ok {
		t.Fatalf("inside = %v, %v", ok, err)
	}
	if ok, _ := m.Inside(ctx, ws.ID, "../a.txt"); ok {
		t.Fatal("outside path reported inside")
	}
}

func TestRunCommandNeedsTrust(t *testing.T) {
	m, root := setup(t)
	ctx := context.Background()
	ws, _ := m.Open(ctx, root)
	if _, err := m.RunCommand(ctx, ws, "echo hi"); err == nil {
		t.Fatal("untrusted command ran")
	}
	if err := m.SetTrusted(ctx, ws.ID, true); err != nil {
		t.Fatal(err)
	}
	ws.Trusted = true
	command := "echo trusted-ok"
	if runtime.GOOS == "windows" {
		command = "Write-Output trusted-ok"
	}
	res, err := m.RunCommand(ctx, ws, command)
	if err != nil {
		t.Fatalf("RunCommand: %v", err)
	}
	if res.ExitCode != 0 || !strings.Contains(res.Output, "trusted-ok") {
		t.Fatalf("result = %+v", res)
	}
}

func TestGitStatusAndDiff(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	m, root := setup(t)
	ctx := context.Background()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q")
	git("checkout", "-q", "-b", "main")
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
	git("add", "-A")
	git("commit", "-q", "-m", "init")
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("two\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "new.txt"), []byte("new\n"), 0o644)

	status, err := m.GitStatus(ctx, root)
	if err != nil {
		t.Fatalf("GitStatus: %v", err)
	}
	if !status.IsGit || status.Branch != "main" || len(status.Files) != 2 {
		t.Fatalf("status = %+v", status)
	}
	diff, err := m.GitDiff(ctx, root, "a.txt")
	if err != nil || !strings.Contains(diff, "-one") || !strings.Contains(diff, "+two") {
		t.Fatalf("diff = %q, %v", diff, err)
	}
	untracked, err := m.GitDiff(ctx, root, "new.txt")
	if err != nil || !strings.Contains(untracked, "Untracked file") {
		t.Fatalf("untracked = %q, %v", untracked, err)
	}
	if ws, err := m.Open(ctx, root); err != nil || !ws.IsGit || ws.Branch != "main" {
		t.Fatalf("git info = %+v, %v", ws, err)
	}
}

var _ = contract.WorkspaceID("")
