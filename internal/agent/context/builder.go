package context

import (
	"fmt"
	"runtime"
	"strings"
	"time"
)

// Builder composes prompt sections. A Builder is cheap; create one per model
// request so dynamic fields (model, mode, goal) are never stale.
type Builder struct {
	cfg   Config
	extra []Section
}

// New returns a builder for cfg.
func New(cfg Config) *Builder { return &Builder{cfg: cfg} }

// AddSection appends a custom section.
func (b *Builder) AddSection(s Section) *Builder {
	if strings.TrimSpace(s.Content) == "" {
		return b
	}
	if s.Chars == 0 {
		s.Chars = len([]rune(s.Content))
	}
	if s.Tokens == 0 {
		s.Tokens = EstimateTokens(s.Content)
	}
	b.extra = append(b.extra, s)
	return b
}

// Build assembles the sections into provider-visible messages.
func (b *Builder) Build() BuildResult {
	cfg := b.cfg
	if cfg.Date.IsZero() {
		cfg.Date = time.Now()
	}
	env := cfg.Env
	if env.Cwd == "" {
		env.Cwd = cfg.Workspace
	}
	if env.Platform == "" {
		env.Platform = platformName()
	}
	if env.Shell == "" {
		env.Shell = cfg.Shell
	}
	if env.Shell == "" {
		env.Shell = DefaultShell()
	}
	if env.Model == "" {
		env.Model = cfg.Model
	}

	var sections []Section
	sections = append(sections,
		newSection("Product prefix", SourceCLIPrefix, InjectSystem, CacheStable, productPrefix()),
		newSection("Agent identity", SourceIdentity, InjectSystem, CacheStable, identity()),
		newSection("Dynamic behavior", SourceDynamicBehavior, InjectSystem, CacheStable, dynamicBehavior()),
		newSection("Environment", SourceEnvInfo, InjectSystem, CacheDynamic, environment(env)),
		newSection("Session context", SourceSessionContext, InjectSystem, CacheDynamic, sessionContext(cfg)),
	)
	if cfg.Instructions.Content != "" {
		sections = append(sections, newSection("User instructions", SourceRequestUserCtx, InjectSystem, CacheStable,
			userInstructions(cfg.Instructions)))
	}
	if cfg.Memory != "" {
		sections = append(sections, newSection("Project memory", SourceMemory, InjectMetaUser, CacheDynamic, cfg.Memory))
	}
	if cfg.Skills != "" {
		sections = append(sections, newSection("Skills", SourceSkills, InjectMetaUser, CacheDynamic, cfg.Skills))
	}
	if cfg.Desktop != "" {
		sections = append(sections, newSection("Desktop context", SourceDesktopContext, InjectMetaUser, CacheDynamic, cfg.Desktop))
	}
	if cfg.Subagent != "" {
		sections = append(sections, newSection("Subagent profile", SourceSubagentPrompt, InjectSystem, CacheStable, cfg.Subagent))
	}
	if cfg.SubagentNotes != "" {
		sections = append(sections, newSection("Subagent notes", SourceSubagentNotes, InjectMetaUser, CacheDynamic, cfg.SubagentNotes))
	}
	if cfg.WorkflowActor != "" {
		sections = append(sections, newSection("Workflow actor", SourceWorkflowActor, InjectSystem, CacheStable, cfg.WorkflowActor))
	}
	sections = append(sections, newSection("Context management", SourceContextManagement, InjectSystem, CacheStable, contextManagement(cfg)))
	sections = append(sections, newSection("Current date", SourceCurrentDate, InjectMetaUser, CacheDynamic,
		"Current date: "+cfg.Date.Format("2006-01-02")))
	if cfg.ExtraSystem != "" {
		sections = append(sections, newSection("Additional user instructions", SourceCustomSystem, InjectSystem, CacheStable, cfg.ExtraSystem))
	}
	sections = append(sections, b.extra...)

	var stable, dynamic, meta strings.Builder
	for _, s := range sections {
		if strings.TrimSpace(s.Content) == "" {
			continue
		}
		switch s.InjectionTarget {
		case InjectMetaUser:
			if meta.Len() > 0 {
				meta.WriteString("\n\n")
			}
			meta.WriteString(s.Content)
		default:
			if s.CacheHint == CacheStable {
				if stable.Len() > 0 {
					stable.WriteString("\n\n")
				}
				stable.WriteString(s.Content)
			} else {
				if dynamic.Len() > 0 {
					dynamic.WriteString("\n\n")
				}
				dynamic.WriteString(s.Content)
			}
		}
	}

	res := BuildResult{Sections: sections, MetaUser: meta.String()}
	if stable.Len() > 0 {
		res.System = stable.String()
	}
	if dynamic.Len() > 0 {
		if res.System != "" {
			res.System += "\n\n"
		}
		res.System += dynamic.String()
	}
	if res.System != "" {
		res.Messages = append(res.Messages, Message{Role: "system", Content: res.System, CacheControl: "ephemeral"})
	}
	if res.MetaUser != "" {
		res.Messages = append(res.Messages, Message{Role: "user", Content: res.MetaUser, CacheControl: "ephemeral"})
	}
	for _, s := range sections {
		res.TotalChars += s.Chars
		res.TotalTokens += s.Tokens
	}
	return res
}

func productPrefix() string {
	return "You are Poietica, a local AI coding agent running inside a native desktop workbench. " +
		"You help the user understand and change their local projects."
}

func identity() string {
	return "The main coding agent identity is fixed as poietica-agent. " +
		"Runtime metadata must not be spliced into the identity sentence."
}

func dynamicBehavior() string {
	return strings.Join([]string{
		"- Do not guess or invent repository facts. Read the relevant files and inspect existing patterns before proposing or making changes.",
		"- Tool results and user messages may include <system-reminder> or other tags. Those tags carry system context and are not tied to the specific tool result or user message that contains them.",
		"- Fix root causes when possible, keep changes focused, update documentation when needed, and verify meaningful changes with focused checks.",
		"- Ask for confirmation before destructive, hard-to-reverse, shared-system, or externally visible actions.",
		"- Keep responses brief and concise. When referencing a function or code snippet, use file_path:line_number.",
		"- If a tool is denied by the user, do not retry it unchanged; ask or choose another approach.",
	}, "\n")
}

func environment(env EnvInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Working directory: %s\n", empty(env.Cwd, "(none)"))
	fmt.Fprintf(&b, "Platform: %s\n", empty(env.Platform, platformName()))
	fmt.Fprintf(&b, "Shell: %s\n", empty(env.Shell, DefaultShell()))
	if env.OSVersion != "" {
		fmt.Fprintf(&b, "OS version: %s\n", env.OSVersion)
	}
	if env.Model != "" {
		fmt.Fprintf(&b, "Active model: %s\n", env.Model)
	}
	if env.Cwd != "" {
		if env.IsGitRepo {
			fmt.Fprintf(&b, "Git repository: yes")
			if env.GitBranch != "" {
				fmt.Fprintf(&b, " (branch %s", env.GitBranch)
				if env.GitMain != "" && env.GitMain != env.GitBranch {
					fmt.Fprintf(&b, ", main %s", env.GitMain)
				}
				b.WriteString(")")
			}
			b.WriteString("\n")
			if env.GitUser != "" {
				fmt.Fprintf(&b, "Git user: %s\n", env.GitUser)
			}
			if env.GitStatus != "" {
				fmt.Fprintf(&b, "Git status: %s\n", env.GitStatus)
			}
			if len(env.RecentCommit) > 0 {
				b.WriteString("Recent commits:\n")
				for _, c := range env.RecentCommit {
					fmt.Fprintf(&b, "- %s\n", c)
				}
			}
		} else {
			b.WriteString("Git repository: no\n")
		}
	}
	return b.String()
}

func sessionContext(cfg Config) string {
	var b strings.Builder
	mode := cfg.ApprovalMode
	if mode == "" {
		mode = "build"
	}
	fmt.Fprintf(&b, "Collaboration posture: %s\n", mode)
	switch mode {
	case "plan":
		b.WriteString("This thread is in PLAN mode. Do not modify any file or run mutating commands. " +
			"Investigate with read-only tools, then present a concrete plan and wait for the user.\n")
	case "build":
		b.WriteString("Ask before workspace writes and commands; read-only tools run freely.\n")
	case "edit":
		b.WriteString("Workspace file edits are automatic; commands and other side effects ask.\n")
	case "guarded":
		b.WriteString("Run ordinary tools freely, but ask before destructive commands.\n")
	case "yolo":
		b.WriteString("Approval prompts are skipped for ordinary tools; still avoid destructive actions without need.\n")
	}
	if cfg.ThreadMode == "goal" {
		fmt.Fprintf(&b, "This thread is in GOAL mode. Keep working toward the goal until it is done: %s\n", cfg.Goal)
		b.WriteString("Report progress and ask only when a decision genuinely requires the user.\n")
	}
	if cfg.ContextWindow > 0 {
		fmt.Fprintf(&b, "Context window: %d tokens", cfg.ContextWindow)
		if cfg.ContextUsed > 0 {
			fmt.Fprintf(&b, " (about %d used)", cfg.ContextUsed)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func userInstructions(u UserInstructions) string {
	var b strings.Builder
	b.WriteString("Workspace instructions")
	if u.Path != "" {
		fmt.Fprintf(&b, " from %s", u.Path)
	}
	b.WriteString(":\n")
	b.WriteString(u.Content)
	return b.String()
}

func contextManagement(cfg Config) string {
	lines := []string{
		"The runtime compacts old context automatically. A compact boundary means earlier messages are represented by a summary; the full transcript remains on disk.",
		"Tool output beyond the tool's output budget is written to an artifact file. The result names the path; read it if you need the full output.",
		"If the user interrupts a turn, do not treat the partial output as complete. Wait for the next instruction.",
	}
	return strings.Join(lines, "\n")
}

func platformName() string {
	switch runtime.GOOS {
	case "windows":
		return "win32"
	case "darwin":
		return "darwin"
	default:
		return runtime.GOOS
	}
}

func empty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
