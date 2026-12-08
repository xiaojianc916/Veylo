package app

import (
	"context"
	"testing"

	"veylo/internal/agent/prompt"
	"veylo/internal/base/setting"
	"veylo/internal/features/preferences"
)

// TestCompactThresholdsAreSettings checks plan 5.16: the micro and summary
// fractions come from settings, an invalid value falls back, and the summary
// threshold can never fall below the micro one.
func TestCompactThresholdsAreSettings(t *testing.T) {
	a := newTestApp(t)
	scope := setting.Workspace{}
	if got := a.agentMicroThreshold(scope); got != prompt.MicroThreshold {
		t.Fatalf("default micro = %v", got)
	}
	if got := a.agentSummaryThreshold(scope); got != prompt.SummaryThreshold {
		t.Fatalf("default summary = %v", got)
	}
	ctx := context.Background()
	_ = a.settingsStore.SetUser(ctx, preferences.KeyCompactMicro, 0.9)
	_ = a.settingsStore.SetUser(ctx, preferences.KeyCompactSummary, 0.5)
	micro := a.agentMicroThreshold(scope)
	summary := a.agentSummaryThreshold(scope)
	if micro != 0.9 {
		t.Fatalf("micro = %v", micro)
	}
	if summary <= micro {
		t.Fatalf("summary %v is not above micro %v", summary, micro)
	}
	// A value outside (0,1] is ignored rather than disabling compaction.
	_ = a.settingsStore.SetUser(ctx, preferences.KeyCompactMicro, 1.5)
	if got := a.agentMicroThreshold(scope); got != prompt.MicroThreshold {
		t.Fatalf("invalid micro = %v", got)
	}
}
