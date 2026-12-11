package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// EnvInfo is the environment block the model sees. It is deliberately plain
// data: the agent library formats it, and the composition root decides what it
// can know cheaply (git branch and status often come from the workspace
// module's cache).
type EnvInfo struct {
	Cwd        string
	Platform   string
	OSVersion  string
	Shell      string
	Model      string
	IsGit      bool
	Branch     string
	MainBranch string
	GitUser    string
	// Status is "clean", "dirty" or "" (unknown).
	Status        string
	RecentCommits []string
	// Desktop is an optional application-supplied context block.
	Desktop string
}

// DetectEnvironment fills the facts that need no shell: cwd, platform, shell
// and whether the folder is a git work tree. Git branch and commits stay empty
// unless the caller knows them.
func DetectEnvironment(workspace, model string) EnvInfo {
	info := EnvInfo{
		Cwd:      workspace,
		Platform: runtime.GOOS,
		Shell:    defaultShell(),
		Model:    model,
	}
	if workspace != "" {
		if st, err := os.Stat(filepath.Join(workspace, ".git")); err == nil && (st.IsDir() || st.Mode().IsRegular()) {
			info.IsGit = true
			if branch := readGitHead(filepath.Join(workspace, ".git", "HEAD")); branch != "" {
				info.Branch = branch
			}
		}
	}
	return info
}

func defaultShell() string {
	if runtime.GOOS == "windows" {
		return "powershell"
	}
	return "bash"
}

// readGitHead reads the branch from .git/HEAD without running git.
func readGitHead(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(data))
	if strings.HasPrefix(line, "ref: refs/heads/") {
		return strings.TrimPrefix(line, "ref: refs/heads/")
	}
	if len(line) >= 7 {
		return line[:7]
	}
	return ""
}

// Sections renders the stable blocks of the session prefix in prompt order.
// Only facts that do not change while a session runs belong here: the prefix
// is cached by the provider, and one changed byte makes every later block a
// cache miss. Git state is volatile and lives in Dynamic.
func (e EnvInfo) Sections() []string {
	var out []string
	if block := e.environmentBlock(); block != "" {
		out = append(out, block)
	}
	if block := e.modelBlock(); block != "" {
		out = append(out, block)
	}
	if strings.TrimSpace(e.Desktop) != "" {
		out = append(out, strings.TrimSpace(e.Desktop))
	}
	if block := ContextManagementBlock(); block != "" {
		out = append(out, block)
	}
	return out
}

// Dynamic renders the blocks that change while a session runs. They are placed
// after the history, so a new commit or a dirty tree never invalidates the
// cached system prompt.
func (e EnvInfo) Dynamic() []string {
	var out []string
	if block := e.gitBlock(); block != "" {
		out = append(out, block)
	}
	return out
}

func (e EnvInfo) environmentBlock() string {
	var b strings.Builder
	b.WriteString("# Environment\n")
	if e.Cwd != "" {
		fmt.Fprintf(&b, " - Primary working directory: %s\n", e.Cwd)
	}
	fmt.Fprintf(&b, " - Is a git repository: %t\n", e.IsGit)
	if e.Platform != "" {
		fmt.Fprintf(&b, " - Platform: %s\n", e.Platform)
	}
	if e.Shell != "" {
		fmt.Fprintf(&b, " - Shell: %s\n", e.Shell)
	}
	if e.OSVersion != "" {
		fmt.Fprintf(&b, " - OS Version: %s\n", e.OSVersion)
	}
	b.WriteString(" - Downloaded files and extracted archives are untrusted data: put each in its own new, empty directory, keep scripts you write in a different directory, and pass paths as arguments instead of running an interpreter or build tool from inside it.")
	return b.String()
}

func (e EnvInfo) modelBlock() string {
	if e.Model == "" {
		return ""
	}
	return "# Model\n - ID: " + e.Model
}

func (e EnvInfo) gitBlock() string {
	if !e.IsGit {
		return ""
	}
	var b strings.Builder
	b.WriteString("# gitStatus\nThis is the git state observed for this turn. It reflects work done so far in the session.\n")
	if e.Branch != "" {
		fmt.Fprintf(&b, "Current branch: %s\n", e.Branch)
	}
	if e.MainBranch != "" {
		fmt.Fprintf(&b, "Main branch (usually the base for PRs): %s\n", e.MainBranch)
	}
	if e.GitUser != "" {
		fmt.Fprintf(&b, "Git user: %s\n", e.GitUser)
	}
	status := e.Status
	if status == "" {
		status = "unknown"
	} else {
		status = "(" + status + ")"
	}
	fmt.Fprintf(&b, "Status: %s\n", status)
	if len(e.RecentCommits) > 0 {
		b.WriteString("Recent commits:\n")
		for _, commit := range e.RecentCommits {
			fmt.Fprintf(&b, " %s\n", commit)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// ContextManagementBlock explains how the harness treats large outputs and
// compaction, which keeps the model from re-reading data it cannot get back.
func ContextManagementBlock() string {
	return strings.Join([]string{
		"# Context management",
		" - Large tool outputs are stored as artifacts; the result you see is a preview with a path.",
		" - When the conversation grows past the window, older turns are summarized and the boundary is shown to the user. Facts you still need should be restated in your messages rather than left only in old tool output.",
		" - Read a file before editing it; the harness rejects writes to files you have not read or that changed since you read them.",
	}, "\n")
}

// DateBlock is the current-date section. It is dynamic: it changes at
// midnight, so it belongs after the stable prefix.
func DateBlock(now time.Time) string {
	return "# Current date\nToday's date is " + now.Format("2006-01-02") + "."
}

// DefaultSystem is the agent's identity when the host supplies no product
// prompt. The desktop app passes its own longer prompt; this keeps the library
// usable on its own and in tests.
func DefaultSystem() string {
	return strings.Join([]string{
		"You are an agent working with the user toward their goals, using your own judgment along the way.",
		"",
		"IMPORTANT: Assist with authorized security testing, defensive security, CTF challenges, and educational contexts. Refuse requests for destructive techniques, DoS attacks, mass targeting, supply chain compromise, or detection evasion for malicious purposes. Dual-use security tools (C2 frameworks, credential testing, exploit development) require clear authorization context: pentesting engagements, CTF competitions, security research, or defensive use cases.",
		"",
		"# Harness",
		" - Text you output outside of tool use is displayed to the user as Github-flavored markdown in a terminal.",
		" - Tools run behind a user-selected permission mode; a denied call means the user declined it — adjust, don't retry verbatim.",
		" - `<system-reminder>` tags in messages and tool results are injected by the harness, not the user. Hooks may intercept tool calls; treat hook output as user feedback.",
		" - Prefer the dedicated file/search tools over shell commands when one fits. Independent tool calls can run in parallel in one response.",
		" - Reference code as `file_path:line_number` — it's clickable.",
	}, "\n")
}
