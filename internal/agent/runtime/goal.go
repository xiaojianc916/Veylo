package runtime

import (
	"context"
	"strings"

	"poietica/internal/agent/model"
	"poietica/internal/agent/providers"
)

// GoalVerifier decides whether a goal-mode thread has actually finished. The
// main loop only continues when a verifier says the goal is still open, so a
// goal thread cannot spin forever on its own optimism.
type GoalVerifier interface {
	Verify(ctx context.Context, goal string, transcript []providers.Message) (done bool, reason string, err error)
}

// ModelGoalVerifier asks a model to judge completion. It expects a terse
// machine-readable answer and treats anything ambiguous as "not done".
type ModelGoalVerifier struct {
	Client providers.Client
	Model  string
}

// Verify implements GoalVerifier.
func (v ModelGoalVerifier) Verify(ctx context.Context, goal string, transcript []providers.Message) (bool, string, error) {
	if v.Client == nil {
		return false, "no verifier model", nil
	}
	var b strings.Builder
	b.WriteString("Goal:\n")
	b.WriteString(goal)
	b.WriteString("\n\nConversation so far:\n")
	for _, m := range transcript {
		if m.Role == "tool" {
			continue
		}
		b.WriteString(m.Role)
		b.WriteString(": ")
		b.WriteString(truncateRunes(m.Content, 2000))
		b.WriteString("\n")
	}
	b.WriteString("\nIs the goal fully complete? Reply with exactly one line: DONE <reason> or CONTINUE <reason>.")
	stream, err := model.Stream(ctx, v.Client, providers.Request{
		Model: v.Model, Messages: []providers.Message{{Role: "user", Content: b.String()}}, MaxTokens: 256,
	}, model.DefaultRetryPolicy())
	if err != nil {
		return false, "", err
	}
	res := model.Collect(ctx, stream)
	if res.Error != nil {
		return false, "", res.Error
	}
	line := strings.TrimSpace(strings.Split(res.Text, "\n")[0])
	upper := strings.ToUpper(line)
	if strings.HasPrefix(upper, "DONE") {
		return true, strings.TrimSpace(line[len("DONE"):]), nil
	}
	return false, strings.TrimSpace(strings.TrimPrefix(line, "CONTINUE")), nil
}

// GoalContinuation is the message injected when a goal turn ends but the goal
// is still open. It is a normal user message so the next request can act on it.
func GoalContinuation(reason string) string {
	var b strings.Builder
	b.WriteString("<system-reminder>\n")
	b.WriteString("The goal is not complete yet. Continue working toward it. ")
	if strings.TrimSpace(reason) != "" {
		b.WriteString("Verifier note: ")
		b.WriteString(reason)
		b.WriteString(" ")
	}
	b.WriteString("Do not stop just to summarize; make the next concrete step. If a decision genuinely needs the user, ask.\n")
	b.WriteString("</system-reminder>")
	return b.String()
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
