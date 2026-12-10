package view_test

import (
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/features/conversation/view"
	"veylo/internal/ui/uitest"
)

// TestToolDetailAtHiDPI covers the window's scale: the card must open at 150%
// as at 100%.
func TestToolDetailAtHiDPI(t *testing.T) {
	c, r := shellCall("echo one")
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "go"}}},
		{ID: "a1", Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartToolCall, Call: c},
			{Kind: core.PartToolResult, Result: r},
		}},
	}})
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.SetScale(1.5)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("已执行"); err != nil {
		t.Fatalf("click row: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("OUT-echo one") {
		t.Fatalf("no detail at 1.5x: %q", tt.Texts())
	}
}
