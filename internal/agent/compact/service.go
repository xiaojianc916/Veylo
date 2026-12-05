package compact

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/providers"
)

// SummaryPrefix marks the synthetic user message that carries a summary.
const SummaryPrefix = "[Conversation summary — earlier messages were compacted]"

// Service applies the compaction policy.
type Service struct {
	cfg        Config
	summarizer Summarizer
}

// New builds a compaction service. A nil summarizer disables full compaction
// but keeps microcompaction available.
func New(cfg Config, summarizer Summarizer) *Service {
	if cfg.Threshold == 0 {
		cfg = DefaultConfig()
	}
	return &Service{cfg: cfg, summarizer: summarizer}
}

// Config returns the effective configuration.
func (s *Service) Config() Config { return s.cfg }

// ShouldCompact reports whether a request should trigger automatic compaction.
func (s *Service) ShouldCompact(tokens, window int) bool {
	return ShouldCompact(tokens, window, s.cfg)
}

// MicrocompactOnly applies local tool-result cleanup and reports whether it
// changed anything.
func (s *Service) MicrocompactOnly(messages []providers.Message) Result {
	before := EstimateTokens(messages)
	out, cleared, kept := Microcompact(messages, s.cfg.KeepRecentToolResults)
	return Result{
		Compacted:      len(cleared) > 0,
		Microcompacted: len(cleared) > 0,
		Messages:       out,
		TokensBefore:   before,
		TokensAfter:    EstimateTokens(out),
		ClearedToolIDs: cleared,
		KeptToolIDs:    kept,
	}
}

// Compact runs the full policy: microcompact first, then a model summary when
// the conversation is still over budget. Auto compaction never errors when
// the conversation already fits.
func (s *Service) Compact(ctx context.Context, sessionID, turnID string, messages []providers.Message, window int, trigger Trigger) (Result, error) {
	before := EstimateTokens(messages)
	if trigger == TriggerAuto && !s.ShouldCompact(before, window) {
		return Result{Messages: messages, TokensBefore: before, TokensAfter: before}, nil
	}

	micro := s.MicrocompactOnly(messages)
	if trigger == TriggerAuto && !ShouldCompact(micro.TokensAfter, window, s.cfg) {
		return micro, nil
	}
	if s.summarizer == nil {
		if trigger == TriggerAuto {
			return micro, nil
		}
		return Result{}, errors.New("compaction needs a summarizer model")
	}

	prompt := SummaryPrompt(micro.Messages, 60000)
	attempts := 1
	if trigger == TriggerAuto {
		attempts = s.cfg.SummaryAttempts
		if attempts <= 0 {
			attempts = 3
		}
	}
	summary, err := s.summarize(ctx, prompt, attempts)
	if err != nil {
		return Result{}, fmt.Errorf("compact summary: %w", err)
	}
	if strings.TrimSpace(summary) == "" {
		return Result{}, errors.New("Failed to generate compact summary")
	}

	cut := recentCut(micro.Messages, s.cfg.PreserveRecentMessages)
	kept := micro.Messages[cut:]
	post := make([]providers.Message, 0, len(kept)+1)
	post = append(post, providers.Message{Role: "user", Content: SummaryPrefix + "\n\n" + summary})
	post = append(post, kept...)

	// Last resort: drop old kept turns until the post-compact request fits.
	for len(post) > 3 && ShouldCompact(EstimateTokens(post), window, s.cfg) {
		next := recentCut(post[1:], maxInt(2, s.cfg.PreserveRecentMessages/2))
		if next <= 0 {
			break
		}
		post = append(post[:1], post[1+next:]...)
	}

	after := EstimateTokens(post)
	boundary := &Boundary{
		ID:             core.NewID("cmp"),
		SessionID:      sessionID,
		TurnID:         turnID,
		Trigger:        trigger,
		Summary:        summary,
		KeptFrom:       cut,
		DroppedThrough: cut - 1,
		MessagesBefore: len(messages),
		MessagesAfter:  len(post),
		TokensBefore:   before,
		TokensAfter:    after,
		CreatedAt:      time.Now(),
	}
	return Result{
		Compacted:      true,
		Microcompacted: micro.Microcompacted,
		Boundary:       boundary,
		Messages:       post,
		TokensBefore:   before,
		TokensAfter:    after,
		ClearedToolIDs: micro.ClearedToolIDs,
		KeptToolIDs:    micro.KeptToolIDs,
		Summary:        summary,
	}, nil
}

// summarize runs the summary request with bounded retries. An empty or
// unparseable reply is retried for auto compaction; manual compaction gets one
// attempt so the user sees the failure immediately.
func (s *Service) summarize(ctx context.Context, prompt string, attempts int) (string, error) {
	if attempts <= 0 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		text, err := s.summarizer.Summarize(ctx, SummarySystem, prompt)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		if summary := CleanSummary(text, false); summary != "" {
			return summary, nil
		}
		lastErr = errors.New("Failed to generate compact summary")
	}
	if lastErr == nil {
		lastErr = errors.New("Failed to generate compact summary")
	}
	return "", lastErr
}

func recentCut(messages []providers.Message, preserve int) int {
	if preserve <= 0 {
		preserve = 8
	}
	if len(messages) <= preserve {
		return 0
	}
	idx := len(messages) - preserve
	for idx > 0 && messages[idx].Role != "user" {
		idx--
	}
	if idx <= 0 {
		return len(messages) - preserve
	}
	return idx
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
