package contract

import "time"

type ModelRef struct {
	ProfileID string
	Provider  string
	Model     string
	Role      string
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
	Tools           bool
	ParallelTools   bool
	Vision          bool
	PromptCache     bool
	ReasoningLevels []string
	SchemaDialect   string
}

type Pricing struct {
	InputPerMTok  float64
	OutputPerMTok float64
	Currency      string
}

type ModelCatalog interface {
	Models() []ModelInfo
	Resolve(role string, threadProfileID string) (ModelRef, bool)
}

type ModelChanged struct {
	Thread ThreadID
	Model  ModelRef
	At     time.Time
}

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
