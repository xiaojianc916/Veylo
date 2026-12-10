package view_test

import (
	"encoding/json"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/contract"
	"veylo/internal/features/conversation/view"
	"veylo/internal/ui/uitest"

	"github.com/egoist/mygo/ui"
)

func shellCall(command string) (*core.ToolCall, *core.ToolResult) {
	c := &core.ToolCall{ID: core.NewCallID(), Name: "shell", Args: json.RawMessage(`{"command":` + strconvQuote(command) + `}`)}
	r := &core.ToolResult{CallID: c.ID, Content: []core.Part{{Kind: core.PartText, Text: "OUT-" + command}}}
	return c, r
}

// TestToolRowOpensItsDetail covers a standalone tool row: opening it shows the
// command and its output in the card.
func TestToolRowOpensItsDetail(t *testing.T) {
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
	tt.Frame()
	tt.Frame()
	if err := tt.Click("已执行"); err != nil {
		t.Fatalf("click row: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("OUT-echo one") || !tt.HasText("$") {
		t.Fatalf("no detail: %q", tt.Texts())
	}
}

// TestGroupChildOpensItsDetail covers a row inside an open summary group: the
// card opens there too, under the group's rule.
func TestGroupChildOpensItsDetail(t *testing.T) {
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
		{ID: "a2", Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartText, Text: "done"}}},
	}})
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("已处理"); err != nil {
		t.Fatalf("open work: %v", err)
	}
	tt.Frame()
	if err := tt.Click("已执行 2 命令"); err != nil {
		t.Fatalf("open group: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if err := tt.Click("已执行"); err != nil {
		t.Fatalf("click child row: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "OUT-echo one") {
		t.Fatalf("no detail: %q", tt.Texts())
	}
}

// TestToolDetailSurvivesAnEmptyRenderer covers a registered renderer that
// draws nothing: the native card must still open, never an empty fold.
func TestToolDetailSurvivesAnEmptyRenderer(t *testing.T) {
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
	m.Slot = func(id contract.SlotID, values map[string]string) []ui.Element {
		if id != contract.SlotToolRenderer {
			return nil
		}
		// An empty column: the contribution matches but draws nothing.
		return []ui.Element{ui.Column()}
	}
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("已执行"); err != nil {
		t.Fatalf("click row: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("OUT-echo one") {
		t.Fatalf("the native card was suppressed by an empty renderer: %q", tt.Texts())
	}
}
