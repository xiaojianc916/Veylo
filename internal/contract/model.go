// owner: features/models

package contract

import "time"

// ModelRef names a model and the profile that reaches it. It is the only way
// other features refer to a model: adapter details stay inside the model layer.
type ModelRef struct {
	ProfileID string
	Provider  string
	Model     string
	// Role is the slot the model serves (main, fast, compact, subagent).
	Role string
}

// IsZero reports whether no model was chosen.
func (m ModelRef) IsZero() bool { return m.Model == "" && m.ProfileID == "" }

// ModelInfo is the description the UI and the agent need.
type ModelInfo struct {
	Ref           ModelRef
	DisplayName   string
	ContextWindow int
	MaxOutput     int
	Caps          ModelCaps
	Pricing       Pricing
}

// ModelCaps are the optional capabilities of a model.
type ModelCaps struct {
	Tools         bool
	ParallelTools bool
	Vision        bool
	PromptCache   bool
	// ReasoningLevels lists the reasoning efforts the model accepts, in
	// increasing order; empty means the model has no reasoning setting.
	ReasoningLevels []string
	SchemaDialect   string
}

// Pricing is the list price per million tokens.
type Pricing struct {
	InputPerMTok  float64
	OutputPerMTok float64
	Currency      string
}

// ModelCatalog is what other features query for the picker and for defaults.
type ModelCatalog interface {
	Models() []ModelInfo
	Resolve(role string, threadProfileID string) (ModelRef, bool)
}

// ModelChanged is published when a thread's model changes.
type ModelChanged struct {
	Thread ThreadID
	Model  ModelRef
	At     time.Time
}

// TokenUsage is token accounting for a turn or a request.
type TokenUsage struct {
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	Cost             float64
}

// Add returns u plus v.
func (u TokenUsage) Add(v TokenUsage) TokenUsage {
	return TokenUsage{
		InputTokens:      u.InputTokens + v.InputTokens,
		OutputTokens:     u.OutputTokens + v.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + v.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + v.CacheWriteTokens,
		Cost:             u.Cost + v.Cost,
	}
}

// Total returns the number of billed tokens.
func (u TokenUsage) Total() int {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}
