package context

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DetectEnv builds the environment snapshot shown to the model. Git commands
// are best-effort and bounded: a missing git binary or a non-repository simply
// yields the non-git fields.
func DetectEnv(workspace, model string) EnvInfo {
	env := EnvInfo{
		Cwd:      workspace,
		Platform: platformName(),
		Shell:    DefaultShell(),
		Model:    model,
	}
	if strings.TrimSpace(workspace) == "" {
		return env
	}
	root := ProjectRoot(workspace)
	env.IsGitRepo = isGitRoot(root)
	if !env.IsGitRepo {
		return env
	}
	env.GitBranch = gitOutput(root, 2*time.Second, "rev-parse", "--abbrev-ref", "HEAD")
	env.GitMain = gitOutput(root, 2*time.Second, "symbolic-ref", "refs/remotes/origin/HEAD")
	env.GitMain = strings.TrimPrefix(env.GitMain, "refs/remotes/origin/")
	env.GitUser = gitOutput(root, 2*time.Second, "config", "user.name")
	status := gitOutput(root, 2*time.Second, "status", "--porcelain")
	if strings.TrimSpace(status) == "" {
		env.GitStatus = "clean"
	} else {
		env.GitStatus = "dirty"
	}
	logs := gitOutput(root, 2*time.Second, "log", "--oneline", "-5")
	if logs != "" {
		env.RecentCommit = strings.Split(logs, "\n")
	}
	return env
}

func gitOutput(dir string, timeout time.Duration, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ShellForWorkspace returns the shell label used in the prompt.
func ShellForWorkspace(workspace string) string {
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(filepath.Join(workspace, "bash.exe")); err == nil {
			return "bash"
		}
		return "cmd"
	}
	return "sh"
}
