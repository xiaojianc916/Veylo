package view_test

import (
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/features/conversation/view"
	"veylo/internal/ui/uitest"
)

// TestRunningGroupOpens covers clicking the summary group while the turn still
// runs: the closed header shows the active row, and a click must reveal the
// rows and then a row's card.
func TestRunningGroupOpens(t *testing.T) {
	c1, r1 := shellCall("echo one")
	c2, r2 := shellCall("echo two")
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "go"}}},
		{ID: "a1", Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartToolCall, Call: c1},
			{Kind: core.PartToolResult, Result: r1},
			{Kind: core.PartToolCall, Call: c2},
			{Kind: core.PartToolResult, Result: r2},
		}},
	}})
	m.Busy.Set(true)
	m.Live.Set(&session.LiveState{Reasoning: "checking things"})
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	tt.Frame()
	joined := strings.Join(tt.Texts(), "|")
	t.Logf("running texts: %q", tt.Texts())
	// The closed header shows the active row: the streaming thought.
	header := ""
	for _, text := range tt.Texts() {
		if strings.Contains(text, "思考") {
			header = text
			break
		}
	}
	if header == "" {
		t.Fatalf("no running group header: %s", joined)
	}
	label := "正在思考"
	if !tt.HasText(label) {
		label = header
	}
	if err := tt.Click(label); err != nil {
		t.Fatalf("click running group: %v", err)
	}
	tt.Frame()
	tt.Frame()
	t.Logf("after group click: %q", tt.Texts())
	if !tt.HasText("已执行") {
		t.Fatalf("rows not revealed: %q", tt.Texts())
	}
	if err := tt.Click("已执行"); err != nil {
		t.Fatalf("click row: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("OUT-echo one") && !tt.HasText("OUT-echo two") {
		t.Fatalf("no detail while running: %q", tt.Texts())
	}
}
