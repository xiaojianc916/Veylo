package models

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"veylo/internal/agent/llm"
	"veylo/internal/agent/llm/anthropic"
	"veylo/internal/agent/llm/openai"
	"veylo/internal/base/secret"
)

func secretRef(id string) secret.Ref {
	return secret.Ref{Owner: "model", Name: id}
}

// ConfigError says a profile cannot be used yet. The code is stable; the view
// supplies the sentence.
type ConfigError struct {
	Code    ConfigCode
	Profile string
}

func (e *ConfigError) Error() string { return "model " + e.Profile + ": " + string(e.Code) }

type ConfigCode string

const (
	ErrMissingKey   ConfigCode = "missing_api_key"
	ErrMissingModel ConfigCode = "missing_model_id"
)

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
		return "", &ConfigError{Code: ErrMissingKey, Profile: p.Name}
	}
	return string(value), nil
}

// ProviderFactory builds one adapter for a profile. A bundled extension
// registers its own family here instead of the app hardcoding every provider.
type ProviderFactory func(p Profile, apiKey string, info llm.ModelInfo) (llm.Provider, error)

func (m *Module) buildProvider(p Profile, apiKey string) (llm.Provider, llm.ModelInfo, error) {
	if p.Model == "" {
		return nil, llm.ModelInfo{}, &ConfigError{Code: ErrMissingModel, Profile: p.Name}
	}
	info := p.Info()
	if info.ContextWindow <= 0 {
		info.ContextWindow = 128000
	}
	if factory := m.providerFactory(p.Family); factory != nil {
		provider, err := factory(p, apiKey, info)
		if err != nil {
			return nil, llm.ModelInfo{}, err
		}
		return m.limited(p, provider), info, nil
	}
	return nil, llm.ModelInfo{}, &ConfigError{Code: ConfigCode("unknown_provider"), Profile: p.Family}
}

// RegisterProvider adds an adapter family at composition time. Registering a
// family twice is a configuration error, not a silent override.
func (m *Module) RegisterProvider(family string, factory ProviderFactory) error {
	if strings.TrimSpace(family) == "" || factory == nil {
		return fmt.Errorf("models: provider family and factory are required")
	}
	m.factoryMu.Lock()
	defer m.factoryMu.Unlock()
	if _, exists := m.factories[family]; exists {
		return fmt.Errorf("models: provider family %q is already registered", family)
	}
	m.factories[family] = factory
	return nil
}

func (m *Module) providerFactory(family string) ProviderFactory {
	m.factoryMu.Lock()
	factory := m.factories[family]
	m.factoryMu.Unlock()
	if factory != nil {
		return factory
	}
	switch family {
	case "", "openai-chat":
		return openAIChatFactory
	case "anthropic":
		return anthropicFactory
	case "openai-responses":
		return openAIResponsesFactory
	}
	return nil
}

func openAIChatFactory(p Profile, apiKey string, info llm.ModelInfo) (llm.Provider, error) {
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	return openai.New(openai.Config{
		BaseURL: base, APIKey: apiKey, Models: []llm.ModelInfo{info},
		HTTP: &http.Client{Timeout: 10 * time.Minute},
	}), nil
}

func openAIResponsesFactory(p Profile, apiKey string, info llm.ModelInfo) (llm.Provider, error) {
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	return openai.NewResponses(openai.Config{
		BaseURL: base, APIKey: apiKey, Models: []llm.ModelInfo{info},
		HTTP: &http.Client{Timeout: 10 * time.Minute},
	}), nil
}

func anthropicFactory(p Profile, apiKey string, info llm.ModelInfo) (llm.Provider, error) {
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	return anthropic.New(anthropic.Config{
		BaseURL: base, APIKey: apiKey, Models: []llm.ModelInfo{info},
		HTTP: &http.Client{Timeout: 10 * time.Minute},
	}), nil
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
