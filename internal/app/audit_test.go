package app

import (
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/locales"
)

// TestAuditCategoryMatches checks the audit page's chips partition the fact
// stream: a decision is not an interaction, a change is not a decision, and
// "all" keeps the three durable categories.
func TestAuditCategoryMatches(t *testing.T) {
	decided := core.SessionEvent{Type: core.TypeToolDecided}
	asked := core.SessionEvent{Type: core.TypeInteractionRequested}
	changed := core.SessionEvent{Type: core.TypeChangeRestored}
	message := core.SessionEvent{Type: core.TypeMessageAssistant}
	cases := []struct {
		event    core.SessionEvent
		category string
		want     bool
	}{
		{decided, "all", true},
		{asked, "all", true},
		{changed, "all", true},
		{message, "all", false},
		{decided, "decisions", true},
		{asked, "decisions", false},
		{asked, "interactions", true},
		{decided, "interactions", false},
		{changed, "changes", true},
		{asked, "changes", false},
	}
	for _, tc := range cases {
		if got := auditMatch(tc.event, tc.category); got != tc.want {
			t.Fatalf("%s in %s = %v, want %v", tc.event.Type, tc.category, got, tc.want)
		}
	}
}

// TestTurnFailureLabelsTheErrorCode checks plan 3.11: the banner explains a
// failed turn from its code, with the provider detail after it.
func TestTurnFailureLabelsTheErrorCode(t *testing.T) {
	failed := session.Projection{TurnStatus: "failed", TurnCode: "auth", TurnReason: "401 unauthorized"}
	got := turnFailure(failed)
	if !strings.Contains(got, locales.WbErrAuth()) || !strings.Contains(got, "401 unauthorized") {
		t.Fatalf("banner = %q", got)
	}
	if got := turnFailure(session.Projection{TurnStatus: "failed", TurnReason: "boom"}); got != "boom" {
		t.Fatalf("codeless banner = %q", got)
	}
	if got := turnFailure(session.Projection{TurnStatus: "cancelled"}); got != "" {
		t.Fatalf("cancelled banner = %q", got)
	}
}
