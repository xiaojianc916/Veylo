// Package domain holds Poietica's entities and invariants. It depends on
// nothing else in the project so that every other package may use it.
package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Role is who wrote a message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
	RoleSystem    Role = "system"
)

// MessageStatus is the lifecycle of one message.
type MessageStatus string

const (
	MessageStreaming MessageStatus = "streaming"
	MessageComplete  MessageStatus = "complete"
	MessageError     MessageStatus = "error"
	MessageCancelled MessageStatus = "cancelled"
)

// RunStatus is the lifecycle of one agent run (one user turn).
type RunStatus string

const (
	RunRunning         RunStatus = "running"
	RunWaitingApproval RunStatus = "waiting_approval"
	RunCompleted       RunStatus = "completed"
	RunFailed          RunStatus = "failed"
	RunCancelled       RunStatus = "cancelled"
)

// ApprovalMode is ZCode-style collaboration and permission posture.
type ApprovalMode string

const (
	// ApprovalPlan allows read-only, non-destructive tools only.
	ApprovalPlan ApprovalMode = "plan"
	// ApprovalBuild asks before side effects; read-only tools run freely.
	ApprovalBuild ApprovalMode = "build"
	// ApprovalEdit auto-approves workspace file edits; other side effects ask.
	ApprovalEdit ApprovalMode = "edit"
	// ApprovalYolo skips prompts for ordinary tools.
	ApprovalYolo ApprovalMode = "yolo"
	// ApprovalGuarded allows ordinary tools but asks before destructive ones.
	ApprovalGuarded ApprovalMode = "guarded"
)

// Valid reports whether m is a known approval mode.
func (m ApprovalMode) Valid() bool {
	switch m {
	case ApprovalPlan, ApprovalBuild, ApprovalEdit, ApprovalYolo, ApprovalGuarded:
		return true
	}
	return false
}

// Label is the mode's short user-facing name.
func (m ApprovalMode) Label() string {
	switch m {
	case ApprovalPlan:
		return "Plan"
	case ApprovalEdit:
		return "Edit"
	case ApprovalYolo:
		return "YOLO"
	case ApprovalGuarded:
		return "Guarded"
	default:
		return "Build"
	}
}

// Description explains a mode in settings.
func (m ApprovalMode) Description() string {
	switch m {
	case ApprovalPlan:
		return "Read-only analysis: no file edits or commands."
	case ApprovalEdit:
		return "Workspace edits are automatic; commands and other side effects ask."
	case ApprovalYolo:
		return "Skip approval prompts for ordinary tools."
	case ApprovalGuarded:
		return "Run freely, but ask before destructive commands."
	default:
		return "Ask before writes and commands; read-only tools run freely."
	}
}

// ThreadMode shapes the system prompt.
type ThreadMode string

const (
	ModeChat ThreadMode = "chat"
	ModeGoal ThreadMode = "goal"
)

// Valid reports whether m is a known thread mode.
func (m ThreadMode) Valid() bool {
	switch m {
	case ModeChat, ModeGoal:
		return true
	}
	return false
}

// Label is the mode's short user-facing name.
func (m ThreadMode) Label() string {
	switch m {
	case ModeGoal:
		return "Goal"
	default:
		return "Chat"
	}
}

// PartKind is the kind of one piece of a message.
type PartKind string

const (
	PartText       PartKind = "text"
	PartReasoning  PartKind = "reasoning"
	PartToolCall   PartKind = "tool_call"
	PartToolResult PartKind = "tool_result"
	PartError      PartKind = "error"
)

// ToolStatus is the lifecycle of one tool call.
type ToolStatus string

const (
	ToolPending         ToolStatus = "pending"
	ToolRunning         ToolStatus = "running"
	ToolWaitingApproval ToolStatus = "waiting_approval"
	ToolDone            ToolStatus = "done"
	ToolDenied          ToolStatus = "denied"
	ToolError           ToolStatus = "error"
)

// Safety is what a tool may do to the machine.
type Safety string

const (
	SafetyRead  Safety = "read"
	SafetyWrite Safety = "write"
	SafetyShell Safety = "shell"
)

// ToolCall is one tool invocation requested by the model.
type ToolCall struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Arguments  string     `json:"arguments"` // raw JSON object
	Status     ToolStatus `json:"status"`
	Result     string     `json:"result,omitempty"`
	Error      string     `json:"error,omitempty"`
	Safety     Safety     `json:"safety,omitempty"`
	DurationMS int64      `json:"duration_ms,omitempty"`
}

// Part is a piece of a message: text, reasoning, or a tool call.
type Part struct {
	Kind       PartKind  `json:"kind"`
	Text       string    `json:"text,omitempty"`
	ToolCall   *ToolCall `json:"tool_call,omitempty"`
	ToolCallID string    `json:"tool_call_id,omitempty"`
	ToolName   string    `json:"tool_name,omitempty"`
}

// TextPart returns a text part.
func TextPart(s string) Part { return Part{Kind: PartText, Text: s} }

// ReasoningPart returns a reasoning part.
func ReasoningPart(s string) Part { return Part{Kind: PartReasoning, Text: s} }

// ToolCallPart returns a part holding c.
func ToolCallPart(c ToolCall) Part { return Part{Kind: PartToolCall, ToolCall: &c} }

// Text concatenates the text parts of a message.
func (m Message) Text() string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Kind == PartText {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// Reasoning concatenates the reasoning parts of a message.
func (m Message) Reasoning() string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Kind == PartReasoning {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// ToolCalls returns the tool-call parts of a message.
func (m Message) ToolCalls() []*ToolCall {
	var out []*ToolCall
	for _, p := range m.Parts {
		if p.Kind == PartToolCall && p.ToolCall != nil {
			out = append(out, p.ToolCall)
		}
	}
	return out
}

// Usage is a count of tokens.
type Usage struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

// Message is one turn participant's output.
type Message struct {
	ID        string        `json:"id"`
	ThreadID  string        `json:"thread_id"`
	Seq       int64         `json:"seq"`
	Role      Role          `json:"role"`
	Parts     []Part        `json:"parts"`
	Status    MessageStatus `json:"status"`
	Model     string        `json:"model,omitempty"`
	Usage     Usage         `json:"usage"`
	CreatedAt time.Time     `json:"created_at"`
}

// Thread is a conversation.
type Thread struct {
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Workspace    string       `json:"workspace"`
	ProfileID    string       `json:"profile_id"`
	ApprovalMode ApprovalMode `json:"approval_mode"`
	Mode         ThreadMode   `json:"mode"`
	// Effort is the reasoning level this conversation asks the model for,
	// one of its profile's Efforts; empty means the model's default.
	Effort   string `json:"effort,omitempty"`
	Goal     string `json:"goal,omitempty"`
	Pinned   bool   `json:"pinned"`
	Archived bool   `json:"archived"`
	// Side marks a dock-local side conversation. Side threads never appear
	// in the sidebar; they exist only behind the auxiliary panel that
	// created them.
	Side         bool      `json:"side,omitempty"`
	ParentID     string    `json:"parent_id,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	MessageCount int       `json:"message_count"`
	Preview      string    `json:"preview,omitempty"`
}

// ThreadFilter narrows a thread listing.
type ThreadFilter struct {
	Query           string
	Workspace       string
	IncludeArchived bool
	OnlyArchived    bool
	// IncludeSide also returns dock-local side threads. Listings shown to
	// people leave it false so side conversations stay out of the sidebar.
	IncludeSide bool
	Limit       int
}

// ProfileKind is a provider adapter.
type ProfileKind string

const (
	ProfileOpenAI    ProfileKind = "openai"
	ProfileAnthropic ProfileKind = "anthropic"
	ProfileDemo      ProfileKind = "demo"
)

// Valid reports whether k is a known provider kind.
func (k ProfileKind) Valid() bool {
	switch k {
	case ProfileOpenAI, ProfileAnthropic, ProfileDemo:
		return true
	}
	return false
}

// Label is the provider's short user-facing name.
func (k ProfileKind) Label() string {
	switch k {
	case ProfileAnthropic:
		return "Anthropic"
	case ProfileDemo:
		return "Demo (offline)"
	default:
		return "OpenAI-compatible"
	}
}

// DefaultBaseURL is the endpoint a new profile of kind k starts with.
func (k ProfileKind) DefaultBaseURL() string {
	switch k {
	case ProfileAnthropic:
		return "https://api.anthropic.com"
	case ProfileDemo:
		return ""
	default:
		return "https://api.openai.com/v1"
	}
}

// DefaultModel is the model a new profile of kind k starts with.
func (k ProfileKind) DefaultModel() string {
	switch k {
	case ProfileAnthropic:
		return "claude-sonnet-4-5"
	case ProfileDemo:
		return "poietica-demo"
	default:
		return "gpt-4.1-mini"
	}
}

// Profile is a configured model provider.
type Profile struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Kind        ProfileKind `json:"kind"`
	BaseURL     string      `json:"base_url"`
	Model       string      `json:"model"`
	APIKey      string      `json:"api_key,omitempty"`
	MaxTokens   int         `json:"max_tokens"`
	Temperature float64     `json:"temperature"`
	// Efforts are the reasoning levels the provider reports for this model
	// ("low", "high"…); DefaultEffort is what it runs at unless the composer
	// picks one. Providers without levels leave both empty.
	Efforts       []string  `json:"efforts,omitempty"`
	DefaultEffort string    `json:"default_effort,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// SupportsEffort reports whether the profile accepts effort as a reasoning
// level, so a stale thread effort is never sent to a model without levels.
func (p Profile) SupportsEffort(effort string) bool {
	for _, e := range p.Efforts {
		if e == effort {
			return true
		}
	}
	return false
}

// Run is one agent execution.
type Run struct {
	ID        string    `json:"id"`
	ThreadID  string    `json:"thread_id"`
	Status    RunStatus `json:"status"`
	Error     string    `json:"error,omitempty"`
	Steps     int       `json:"steps"`
	Usage     Usage     `json:"usage"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitempty"`
}

// ApprovalStatus is the lifecycle of a permission request.
type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalDenied   ApprovalStatus = "denied"
	ApprovalExpired  ApprovalStatus = "expired"
)

// Approval is a request to run one tool call.
type Approval struct {
	ID         string         `json:"id"`
	RunID      string         `json:"run_id"`
	ThreadID   string         `json:"thread_id"`
	ToolCallID string         `json:"tool_call_id"`
	ToolName   string         `json:"tool_name"`
	Arguments  string         `json:"arguments"`
	Safety     Safety         `json:"safety"`
	Status     ApprovalStatus `json:"status"`
	Note       string         `json:"note,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	ResolvedAt time.Time      `json:"resolved_at,omitempty"`
}

// UsageRecord is one completed model call.
type UsageRecord struct {
	ID        string    `json:"id"`
	ThreadID  string    `json:"thread_id"`
	RunID     string    `json:"run_id"`
	ProfileID string    `json:"profile_id"`
	Model     string    `json:"model"`
	Usage     Usage     `json:"usage"`
	CreatedAt time.Time `json:"created_at"`
}

// UsageDay is a day of token usage.
type UsageDay struct {
	Day        string `json:"day"`
	Input      int    `json:"input"`
	Output     int    `json:"output"`
	ModelCalls int    `json:"model_calls"`
}

// UsageSummary aggregates usage for the usage page.
type UsageSummary struct {
	Input      int        `json:"input"`
	Output     int        `json:"output"`
	ModelCalls int        `json:"model_calls"`
	ByDay      []UsageDay `json:"by_day"`
	ByModel    []UsageDay `json:"by_model"`
}

// PluginRecord is a plugin's persisted state.
type PluginRecord struct {
	ID        string    `json:"id"`
	Enabled   bool      `json:"enabled"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SummarizeTitle makes a thread title from its first user message.
func SummarizeTitle(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "New thread"
	}
	// First non-empty line, collapsed whitespace.
	for _, line := range strings.Split(s, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			s = line
			break
		}
	}
	const max = 64
	if utf8.RuneCountInString(s) > max {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:max])) + "…"
	}
	return s
}

// Preview makes a one-line preview from a message.
func Preview(s string) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	const max = 120
	if utf8.RuneCountInString(s) > max {
		r := []rune(s)
		s = string(r[:max]) + "…"
	}
	return s
}

// ScheduleKind is how an automation repeats.
type ScheduleKind string

const (
	ScheduleInterval ScheduleKind = "interval"
	ScheduleDaily    ScheduleKind = "daily"
)

// Automation is a scheduled prompt that starts a new thread.
type Automation struct {
	ID              string       `json:"id"`
	Title           string       `json:"title"`
	Prompt          string       `json:"prompt"`
	Workspace       string       `json:"workspace"`
	ProfileID       string       `json:"profile_id"`
	ApprovalMode    ApprovalMode `json:"approval_mode"`
	Mode            ThreadMode   `json:"mode"`
	Enabled         bool         `json:"enabled"`
	Schedule        ScheduleKind `json:"schedule"`
	IntervalMinutes int          `json:"interval_minutes"`
	DailyTime       string       `json:"daily_time"` // HH:MM, local
	LastRunAt       time.Time    `json:"last_run_at"`
	NextRunAt       time.Time    `json:"next_run_at"`
	RunCount        int          `json:"run_count"`
	CreatedAt       time.Time    `json:"created_at"`
}

// ScheduleDescription is a human-readable summary of the automation's rule.
func (a Automation) ScheduleDescription() string {
	if a.Schedule == ScheduleDaily {
		if a.DailyTime == "" {
			return "Daily"
		}
		return "Daily at " + a.DailyTime
	}
	if a.IntervalMinutes <= 0 {
		return "Manual"
	}
	if a.IntervalMinutes%60 == 0 {
		return fmt.Sprintf("Every %d h", a.IntervalMinutes/60)
	}
	return fmt.Sprintf("Every %d min", a.IntervalMinutes)
}
