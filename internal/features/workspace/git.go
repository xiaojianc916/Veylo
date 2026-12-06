package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"poietica/internal/base/proc"
)

// GitFile is one changed path from git status.
type GitFile struct {
	Code string
	Path string
}

// GitStatus is the workspace's uncommitted state.
type GitStatus struct {
	IsGit  bool
	Branch string
	Files  []GitFile
}

// GitStatus reads git status for root. A non-git folder returns IsGit false
// and no error.
func (m *Module) GitStatus(ctx context.Context, root string) (GitStatus, error) {
	if !isGitRepo(ctx, root) {
		return GitStatus{}, nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := proc.Run(runCtx, proc.Spec{
		Path: "git", Args: []string{"-C", root, "status", "--porcelain=v1", "--branch"},
		Timeout: 20 * time.Second, MaxOutput: 2 << 20,
	})
	if err != nil {
		return GitStatus{}, err
	}
	text := res.Stdout
	if res.ExitCode != 0 {
		return GitStatus{}, fmt.Errorf("git status: %s", strings.TrimSpace(text+res.Stderr))
	}
	status := GitStatus{IsGit: true}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "##") {
			status.Branch = parseBranch(strings.TrimSpace(strings.TrimPrefix(line, "##")))
			continue
		}
		if len(line) < 4 {
			continue
		}
		code := line[:2]
		path := strings.TrimSpace(line[3:])
		if i := strings.Index(path, " -> "); i >= 0 {
			path = path[i+4:]
		}
		status.Files = append(status.Files, GitFile{Code: code, Path: path})
	}
	return status, nil
}

// parseBranch strips tracking information from a git status branch line.
func parseBranch(raw string) string {
	if i := strings.Index(raw, "..."); i >= 0 {
		raw = raw[:i]
	}
	if i := strings.Index(raw, " ["); i >= 0 {
		raw = raw[:i]
	}
	return strings.TrimSpace(raw)
}

// Branch returns the checked-out branch, or "" when root is not a git work
// tree. It is the cheap query behind the composer's project shelf.
func (m *Module) Branch(ctx context.Context, root string) string {
	_, branch := gitInfo(ctx, root)
	return branch
}

// GitDiff returns a unified diff for path, or the file's text when it is
// untracked.
func (m *Module) GitDiff(ctx context.Context, root, path string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := proc.Run(runCtx, proc.Spec{
		Path: "git", Args: []string{"-C", root, "diff", "--no-color", "HEAD", "--", path},
		Timeout: 20 * time.Second, MaxOutput: 400 << 10,
	})
	if err != nil {
		return "", err
	}
	diff := res.Stdout
	if strings.TrimSpace(diff) != "" {
		return limitString(diff, 400<<10), nil
	}
	// Untracked files have no diff against HEAD.
	abs, err := safeJoin(root, path)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "No diff available for " + path, nil
	}
	return "Untracked file: " + path + "\n\n" + limitString(string(data), 400<<10), nil
}

// isGitRepo reports whether root is inside a git work tree.
func isGitRepo(ctx context.Context, root string) bool {
	if root == "" {
		return false
	}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := proc.Run(runCtx, proc.Spec{
		Path: "git", Args: []string{"-C", root, "rev-parse", "--is-inside-work-tree"},
		Timeout: 3 * time.Second, MaxOutput: 4 << 10,
	})
	return err == nil && res.ExitCode == 0 && strings.TrimSpace(res.Stdout) == "true"
}

// gitInfo returns whether root is a git repo and its branch.
func gitInfo(ctx context.Context, root string) (bool, string) {
	if !isGitRepo(ctx, root) {
		return false, ""
	}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := proc.Run(runCtx, proc.Spec{
		Path: "git", Args: []string{"-C", root, "rev-parse", "--abbrev-ref", "HEAD"},
		Timeout: 3 * time.Second, MaxOutput: 4 << 10,
	})
	if err != nil || res.ExitCode != 0 {
		return true, ""
	}
	return true, strings.TrimSpace(res.Stdout)
}

// limitString truncates s with a marker.
func limitString(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n… truncated"
}

var _ = filepath.Separator
