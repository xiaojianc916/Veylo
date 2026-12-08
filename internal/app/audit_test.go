package app

import (
	"testing"

	"veylo/internal/agent/core"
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
