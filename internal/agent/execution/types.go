// Package execution owns the tool execution boundary: contract lookup,
// hooks, permission decisions, broker negotiation, timeouts, output
// settlement, artifacts, and read-before-edit state.
//
// It deliberately does not know about the turn loop or the UI. The runtime
// schedules calls and consumes Results; the app renders them.
package execution

import (
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/permission"
)

// Request is one tool invocation.
type Request struct {
	SessionID string
	TurnID    string
	TraceID   core.TraceID
	CallID    string
	ToolName  string
	Arguments string
	DependsOn []string
	Workspace string
	ProfileID string
	RunID     string
	Mode      string
	Depth     int
}

// Result is the settled outcome of one call. Every scheduled call must produce
// one, even when it was skipped, denied, or cancelled: a provider request may
// never contain a dangling tool call.
type Result struct {
	CallID       string
	ToolName     string
	Success      bool
	Denied       bool
	Cancelled    bool
	Skipped      bool
	Output       string
	Display      string
	Error        string
	ArtifactPath string
	Truncated    bool
	DurationMS   int64
	Decision     permission.Decision
	RuleID       string
	Safety       string
	Risk         string
}

// Call is the minimal schedule input.
type Call struct {
	ID        string
	Name      string
	Arguments string
	DependsOn []string
}

// Config tunes the executor.
type Config struct {
	ArtifactsDir          string
	DefaultTimeout        time.Duration
	DefaultMaxOutput      int
	Project               string
	EnforceReadBeforeEdit bool
	// AllowedTools, when non-empty, is a hard allowlist enforced at the
	// executor boundary (subagent policy). It is independent of the model
	// request tool list, so a child cannot call a denied tool by name.
	AllowedTools map[string]bool
}

// DefaultConfig returns conservative defaults.
func DefaultConfig() Config {
	return Config{
		DefaultTimeout:   120 * time.Second,
		DefaultMaxOutput: 48 << 10,
	}
}
