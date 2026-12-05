// Package context assembles the provider-visible system prompt and meta-user
// context. It mirrors ZCode's ContextBuilder: independent sections, stable vs
// dynamic cache hints, and a token estimate per section.
package context

import (
	"runtime"
	"strings"
	"time"
)

// Source identifies where a section came from. The names follow ZCode's
// ContextSource so the mapping is explicit.
type Source string

const (
	SourceCLIPrefix         Source = "cli_prefix"
	SourceIdentity          Source = "identity"
	SourceDynamicBehavior   Source = "dynamic_behavior"
	SourceEnvInfo           Source = "env_info"
	SourceSessionContext    Source = "session_context"
	SourceSkills            Source = "skills"
	SourceTools             Source = "tools"
	SourceRequestUserCtx    Source = "request_user_context"
	SourceMemory            Source = "memory"
	SourceCurrentDate       Source = "current_date"
	SourceCustomSystem      Source = "custom_system_prompt"
	SourceContextManagement Source = "context_management"
	SourceDesktopContext    Source = "desktop_context"
	SourceSubagentPrompt    Source = "subagent_agent_prompt"
	SourceSubagentNotes     Source = "subagent_notes"
	SourceWorkflowActor     Source = "workflow_actor_identity"
)

// InjectionTarget says whether a section is a system message or a meta-user
// prefix message.
type InjectionTarget string

const (
	InjectSystem   InjectionTarget = "system"
	InjectMetaUser InjectionTarget = "meta_user"
)

// CacheHint tells the provider adapter whether a section is stable across
// requests. Stable sections can carry a cache_control marker.
type CacheHint string

const (
	CacheStable  CacheHint = "stable"
	CacheDynamic CacheHint = "dynamic"
)

// Section is one independently measured prompt block.
type Section struct {
	Name            string          `json:"name"`
	Source          Source          `json:"source"`
	InjectionTarget InjectionTarget `json:"injection_target"`
	CacheHint       CacheHint       `json:"cache_hint"`
	Content         string          `json:"content"`
	Chars           int             `json:"chars"`
	Tokens          int             `json:"tokens"`
	Preview         string          `json:"preview"`
}

// Message is one provider-visible prefix message.
type Message struct {
	Role         string `json:"role"`
	Content      string `json:"content"`
	CacheControl string `json:"cache_control,omitempty"`
}

// BuildResult is the structured output of a build. Sections are kept for
// diagnostics even though Messages is what the provider consumes.
type BuildResult struct {
	Sections    []Section `json:"sections"`
	Messages    []Message `json:"messages"`
	TotalChars  int       `json:"total_chars"`
	TotalTokens int       `json:"total_tokens"`
	System      string    `json:"system"`
	MetaUser    string    `json:"meta_user"`
}

// EnvInfo is the environment snapshot shown to the model. Git fields are a
// session-start snapshot so normal repository changes do not invalidate the
// prompt cache.
type EnvInfo struct {
	Cwd          string   `json:"cwd"`
	Platform     string   `json:"platform"`
	Shell        string   `json:"shell"`
	OSVersion    string   `json:"os_version,omitempty"`
	Model        string   `json:"model,omitempty"`
	IsGitRepo    bool     `json:"is_git_repository"`
	GitBranch    string   `json:"git_branch,omitempty"`
	GitMain      string   `json:"git_main_branch,omitempty"`
	GitUser      string   `json:"git_user,omitempty"`
	GitStatus    string   `json:"git_status,omitempty"`
	RecentCommit []string `json:"recent_commits,omitempty"`
}

// UserInstructions is the resolved AGENTS.md/CLAUDE.md content.
type UserInstructions struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Bytes   int    `json:"bytes"`
}

// Config configures a Builder. All fields are plain data; the builder does no
// I/O, which keeps prompt assembly deterministic and testable.
type Config struct {
	Workspace     string
	Model         string
	Shell         string
	ApprovalMode  string
	ThreadMode    string
	Goal          string
	Date          time.Time
	Env           EnvInfo
	Instructions  UserInstructions
	Skills        string
	Memory        string
	ExtraSystem   string
	Desktop       string
	Subagent      string
	SubagentNotes string
	WorkflowActor string
	ContextWindow int
	ContextUsed   int
}

// DefaultShell guesses the shell used by the tool runtime.
func DefaultShell() string {
	if runtime.GOOS == "windows" {
		return "cmd"
	}
	return "sh"
}

// EstimateTokens is ZCode's local estimate: characters divided by three,
// rounded up. Provider usage, when present, is authoritative.
func EstimateTokens(s string) int {
	if s == "" {
		return 0
	}
	return (len([]rune(s)) + 2) / 3
}

// EstimateMessages estimates a provider conversation.
func EstimateMessages(messages []Message) int {
	var n int
	for _, m := range messages {
		n += 8 + EstimateTokens(m.Content)
	}
	return n
}

func newSection(name string, source Source, target InjectionTarget, hint CacheHint, content string) Section {
	content = strings.TrimSpace(content)
	s := Section{
		Name: name, Source: source, InjectionTarget: target, CacheHint: hint, Content: content,
		Chars: len([]rune(content)), Tokens: EstimateTokens(content),
	}
	r := []rune(content)
	if len(r) > 100 {
		s.Preview = string(r[:100])
	} else {
		s.Preview = content
	}
	return s
}
