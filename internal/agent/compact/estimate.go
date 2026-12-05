package compact

import "poietica/internal/agent/providers"

// EstimateTokens is the local token estimate used when the provider has not
// reported usage. It mirrors ZCode's divisor of three characters per token.
func EstimateTokens(messages []providers.Message) int {
	n := 0
	for _, m := range messages {
		n += 8 + charsDiv3(m.Content)
		for _, c := range m.ToolCalls {
			n += 8 + charsDiv3(c.Name+c.Arguments)
		}
	}
	return n
}

func charsDiv3(s string) int {
	if s == "" {
		return 0
	}
	return (len([]rune(s)) + 2) / 3
}

// ShouldCompact reports whether the conversation exceeds the policy threshold.
func ShouldCompact(tokens, window int, cfg Config) bool {
	if !cfg.Enabled || window <= 0 {
		return false
	}
	if cfg.Threshold <= 0 {
		cfg.Threshold = 0.85
	}
	if cfg.ReservedOutputTokens <= 0 {
		cfg.ReservedOutputTokens = 8000
	}
	if cfg.BufferTokens < 0 {
		cfg.BufferTokens = 0
	}
	budget := window - cfg.ReservedOutputTokens - cfg.BufferTokens
	if budget <= 0 {
		budget = window / 2
	}
	return tokens >= int(float64(budget)*cfg.Threshold)
}

// EffectiveBudget is the token budget a request may use before compacting.
func EffectiveBudget(window int, cfg Config) int {
	if window <= 0 {
		return 0
	}
	if cfg.ReservedOutputTokens <= 0 {
		cfg.ReservedOutputTokens = 8000
	}
	budget := window - cfg.ReservedOutputTokens - cfg.BufferTokens
	if budget <= 0 {
		budget = window / 2
	}
	return budget
}
