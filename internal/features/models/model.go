// Package models owns model profiles: the endpoints, models, capabilities,
// prices and role mapping the agent uses.
//
// Credentials never live here: a profile stores a secret reference, and the
// key stays in the credential store. The module builds llm.Provider values from
// a profile, so the rest of the app never branches on provider kinds.
package models

import (
	"veylo/internal/agent/llm"
	"veylo/internal/contract"
)

// Role is a model slot the agent resolves through this module.
type Role string

const (
	RoleMain     Role = "main"
	RoleFast     Role = "fast"
	RoleCompact  Role = "compact"
	RoleSubagent Role = "subagent"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool {
	switch r {
	case RoleMain, RoleFast, RoleCompact, RoleSubagent:
		return true
	}
	return false
}

// Caps is the capability set shown in the picker and used by the loop.
type Caps struct {
	Tools           bool     `json:"tools,omitempty"`
	ParallelTools   bool     `json:"parallelTools,omitempty"`
	Vision          bool     `json:"vision,omitempty"`
	PromptCache     bool     `json:"promptCache,omitempty"`
	ReasoningLevels []string `json:"reasoningLevels,omitempty"`
	SchemaDialect   string   `json:"schemaDialect,omitempty"`
}

// Pricing is the list price per million tokens.
type Pricing struct {
	InputPerMTok  float64 `json:"inputPerMTok,omitempty"`
	OutputPerMTok float64 `json:"outputPerMTok,omitempty"`
	Currency      string  `json:"currency,omitempty"`
}

// Profile is one configured endpoint and model.
type Profile struct {
	ID   string
	Name string
	// Family is openai-chat or anthropic.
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
	// SecretRef is secret://model/<ID>; empty when no key is stored.
	SecretRef string
}

// Ref converts a profile to the cross-feature reference.
func (p Profile) Ref(role Role) contract.ModelRef {
	return contract.ModelRef{ProfileID: p.ID, Provider: p.Family, Model: p.Model, Role: string(role)}
}

// EffectiveEffort returns the reasoning level the model runs at: its stored
// default when that is one of its levels, otherwise the level reasoning models
// normally default to ("high", else the middle of the ladder).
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

// Info converts a profile to the agent's model description.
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
	if p.Family == "anthropic" {
		info.Family = "anthropic"
	} else {
		info.Family = "openai-chat"
	}
	return info
}
