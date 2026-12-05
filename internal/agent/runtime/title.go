package runtime

import (
	"context"
	"strings"

	"poietica/internal/agent/model"
	"poietica/internal/agent/providers"
	"poietica/internal/domain"
)

// GenerateTitle asks a small model for a short thread title. It is a sidecar:
// failure falls back to the first-line title the store already has.
func GenerateTitle(ctx context.Context, client providers.Client, modelName, firstUser string) (string, error) {
	if client == nil || strings.TrimSpace(firstUser) == "" {
		return "", nil
	}
	prompt := "Write a short title (at most 8 words, no quotes, no trailing period) for a conversation that starts with:\n\n" +
		truncateRunes(firstUser, 4000)
	stream, err := model.Stream(ctx, client, providers.Request{
		Model: modelName, Messages: []providers.Message{{Role: "user", Content: prompt}}, MaxTokens: 64,
	}, model.DefaultRetryPolicy())
	if err != nil {
		return "", err
	}
	res := model.Collect(ctx, stream)
	if res.Error != nil {
		return "", res.Error
	}
	title := strings.TrimSpace(strings.Split(res.Text, "\n")[0])
	title = strings.Trim(title, "\"'` ")
	if title == "" {
		return "", nil
	}
	runes := []rune(title)
	if len(runes) > 64 {
		title = string(runes[:64])
	}
	return title, nil
}

// ShouldGenerateTitle reports whether a thread still has its placeholder title.
func ShouldGenerateTitle(t domain.Thread) bool {
	return strings.TrimSpace(t.Title) == "" || t.Title == "New thread"
}
