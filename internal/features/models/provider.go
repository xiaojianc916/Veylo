package models

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"poietica/internal/agent/llm"
	"poietica/internal/agent/llm/anthropic"
	"poietica/internal/agent/llm/openai"
	"poietica/internal/base/secret"
)

// secretRef is the credential reference for a profile.
func secretRef(id string) secret.Ref {
	return secret.Ref{Owner: "model", Name: id}
}

// apiKey reads a profile's key from the credential store.
func (m *Module) apiKey(p Profile) (string, error) {
	if m.deps.Secrets == nil {
		return "", fmt.Errorf("model %s: credential store is not configured", p.Name)
	}
	ref := secretRef(p.ID)
	if p.SecretRef != "" {
		parsed, err := secret.Parse(p.SecretRef)
		if err == nil {
			ref = parsed
		}
	}
	value, err := m.deps.Secrets.Get(ref)
	if err != nil || len(value) == 0 {
		return "", fmt.Errorf("模型 %s 还没有 API Key：请在设置 → 模型中填写", p.Name)
	}
	return string(value), nil
}

// buildProvider returns the adapter and model description for a profile.
func (m *Module) buildProvider(p Profile, apiKey string) (llm.Provider, llm.ModelInfo, error) {
	if p.Model == "" {
		return nil, llm.ModelInfo{}, fmt.Errorf("模型 %s 没有选择 model id", p.Name)
	}
	info := p.Info()
	if info.ContextWindow <= 0 {
		info.ContextWindow = 128000
	}
	httpClient := &http.Client{Timeout: 10 * time.Minute}
	if p.Family == "anthropic" {
		base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
		if base == "" {
			base = "https://api.anthropic.com"
		}
		return m.limited(p, anthropic.New(anthropic.Config{
			BaseURL: base, APIKey: apiKey, Models: []llm.ModelInfo{info}, HTTP: httpClient,
		})), info, nil
	}
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	return m.limited(p, openai.New(openai.Config{
		BaseURL: base, APIKey: apiKey, Models: []llm.ModelInfo{info}, HTTP: httpClient,
	})), info, nil
}

// limited wraps a provider with the profile's shared budget: request rate,
// concurrent streams and the 429 cooldown. The budget lives on the module, so
// every session using the same profile shares it.
func (m *Module) limited(p Profile, provider llm.Provider) llm.Provider {
	m.limMu.Lock()
	defer m.limMu.Unlock()
	limiter, ok := m.limiters[p.ID]
	if !ok {
		cfg := llm.LimiterConfig{RPM: 500, Burst: 20, MaxConcurrent: 8, Cooldown: 15 * time.Second}
		if p.Family == "anthropic" {
			cfg = llm.LimiterConfig{RPM: 50, Burst: 5, MaxConcurrent: 4, Cooldown: 15 * time.Second}
		}
		limiter = llm.NewLimiter(cfg)
		m.limiters[p.ID] = limiter
	}
	return &llm.Limited{P: provider, L: limiter}
}

// SetAPIKey stores a key for a profile and points the profile at it.
func (m *Module) SetAPIKey(ctx context.Context, id, key string) error {
	if m.deps.Secrets == nil {
		return fmt.Errorf("credential store is not configured")
	}
	ref := secretRef(id)
	if err := m.deps.Secrets.Set(ref, []byte(key)); err != nil {
		return err
	}
	p, err := m.Profile(ctx, id)
	if err != nil {
		return err
	}
	p.SecretRef = ref.String()
	return m.Save(ctx, p)
}
