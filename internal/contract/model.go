// owner: features/models

package contract

import "time"

// ModelRef names a model and the profile that reaches it. Other features refer
// to models only through it, so adapter details stay in the model layer.
type ModelRef struct {
	ProfileID string
	Provider  string
	Model     string
	// Role is the slot the model serves (main, fast, compact, subagent).
	Role string
}

func (m ModelRef) IsZero() bool { return m.Model == "" && m.ProfileID == "" }

type ModelInfo struct {
	Ref           ModelRef
	DisplayName   string
	ContextWindow int
	MaxOutput     int
	Caps          ModelCaps
	Pricing       Pricing
}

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

// ModelCatalog is what the picker and default resolution query.
type ModelCatalog interface {
	Models() []ModelInfo
	Resolve(role string, threadProfileID string) (ModelRef, bool)
}

type ModelChanged struct {
	Thread ThreadID
	Model  ModelRef
	At     time.Time
}

// TokenUsage is token accounting for one request. InputTokens is the full
// prompt, with cache reads and writes included as subsets.
type TokenUsage struct {
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	Cost             float64
}

func (u TokenUsage) Add(v TokenUsage) TokenUsage {
	return TokenUsage{
		InputTokens:      u.InputTokens + v.InputTokens,
		OutputTokens:     u.OutputTokens + v.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + v.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + v.CacheWriteTokens,
		Cost:             u.Cost + v.Cost,
	}
}

func (u TokenUsage) Total() int {
	return u.InputTokens + u.OutputTokens
}
