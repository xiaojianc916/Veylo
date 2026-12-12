// Credentials never live here: a profile stores a secret reference and the key
// stays in the credential store.
package models

import (
	"veylo/internal/agent/llm"
	"veylo/internal/contract"
)

type Role string

const (
	RoleMain     Role = "main"
	RoleFast     Role = "fast"
	RoleCompact  Role = "compact"
	RoleSubagent Role = "subagent"
)

func (r Role) Valid() bool {
	switch r {
	case RoleMain, RoleFast, RoleCompact, RoleSubagent:
		return true
	}
	return false
}

type Caps struct {
	Tools           bool     `json:"tools,omitempty"`
	ParallelTools   bool     `json:"parallelTools,omitempty"`
	Vision          bool     `json:"vision,omitempty"`
	PromptCache     bool     `json:"promptCache,omitempty"`
	ReasoningLevels []string `json:"reasoningLevels,omitempty"`
	SchemaDialect   string   `json:"schemaDialect,omitempty"`
}

type Pricing struct {
	InputPerMTok  float64 `json:"inputPerMTok,omitempty"`
	OutputPerMTok float64 `json:"outputPerMTok,omitempty"`
	Currency      string  `json:"currency,omitempty"`
}

type Profile struct {
	ID               string
	Name             string
	Family           string
	BaseURL          string
	Model            string
	ContextWindow    int
	MaxOutput        int
	Temperature      float64
	Caps             Caps
	Pricing          Pricing
	ReasoningLevels  []string
	DefaultReasoning string
	SecretRef        string
}

func (p Profile) Ref(role Role) contract.ModelRef {
	return contract.ModelRef{ProfileID: p.ID, Provider: p.Family, Model: p.Model, Role: string(role)}
}

func (p Profile) EffectiveEffort() string {
	if len(p.ReasoningLevels) == 0 {
		return ""
	}
	if p.DefaultReasoning != "" {
		for _, level := range p.ReasoningLevels {
			if level == p.DefaultReasoning {
				return p.DefaultReasoning
			}
		}
	}
	for _, want := range []string{"high", "medium"} {
		for _, level := range p.ReasoningLevels {
			if level == want {
				return level
			}
		}
	}
	return p.ReasoningLevels[len(p.ReasoningLevels)/2]
}

func (p Profile) Info() llm.ModelInfo {
	info := llm.ModelInfo{
		ID: p.Model, DisplayName: p.Name, ContextWindow: p.ContextWindow,
		MaxOutput: p.MaxOutput,
		Caps: llm.Caps{
			Tools: p.Caps.Tools, ParallelTools: p.Caps.ParallelTools,
			Vision: p.Caps.Vision, PromptCache: p.Caps.PromptCache,
			ReasoningLevels: p.ReasoningLevels, SchemaDialect: p.Caps.SchemaDialect,
		},
		Pricing: llm.Pricing{
			InputPerMTok: p.Pricing.InputPerMTok, OutputPerMTok: p.Pricing.OutputPerMTok,
			Currency: p.Pricing.Currency,
		},
	}
	switch p.Family {
	case "anthropic":
		info.Family = "anthropic"
	case "openai-responses":
		info.Family = "openai-responses"
	default:
		info.Family = "openai-chat"
	}
	return info
}
