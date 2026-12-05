package view_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/agent/core"
	"poietica/internal/agent/session"
	"poietica/internal/features/conversation/view"
)

func approvalInteraction(t *testing.T) core.Interaction {
	t.Helper()
	call := core.ToolCall{ID: core.NewCallID(), Name: "shell", Args: json.RawMessage(`{}`)}
	payload, _ := json.Marshal(core.ApprovalRequest{Items: []core.ApprovalItem{{
		Call: call.ID, Name: "shell", Title: "shell(git status)", Effects: "exec",
	}}})
	return core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionApproval, Payload: payload}
}

func TestHomeRendersComposer(t *testing.T) {
	m := &view.Model{Draft: new(string), Mode: "ask"}
	tt := ui.NewTester(m.Home, 900, 700)
	for _, want := range []string{"开始新的对话", "Message", "Send"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestConversationRendersMessagesToolsAndLive(t *testing.T) {
	draft := ""
	call := core.ToolCall{ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{"path":"a"}`)}
	result := core.ToolResult{CallID: call.ID, Content: []core.Part{{Kind: core.PartText, Text: "file body"}}}
	m := &view.Model{
		Title: "Test thread", Draft: &draft, Mode: "auto", ModelName: "fake",
		Projection: session.Projection{
			Messages: []core.Message{
				{Role: core.RoleUser, ID: "u1", Parts: []core.Part{{Kind: core.PartText, Text: "hello there"}}},
				{Role: core.RoleAssistant, ID: "a1", Parts: []core.Part{
					{Kind: core.PartText, Text: "reading the file"},
					{Kind: core.PartToolCall, Call: &call},
					{Kind: core.PartToolResult, Result: &result},
				}},
				{Role: core.RoleAssistant, ID: "a2", Parts: []core.Part{{Kind: core.PartText, Text: "all done"}}},
			},
		},
		Live: &session.LiveState{Text: "streaming tail"},
		Busy: false,
	}
	tt := ui.NewTester(m.Conversation, 900, 700)
	for _, want := range []string{"Test thread", "hello there", "reading the file", "read", "完成", "all done"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestInteractionCardAnswers(t *testing.T) {
	draft := ""
	in := approvalInteraction(t)
	m := &view.Model{
		Title: "T", Draft: &draft, Projection: session.Projection{Pending: []core.Interaction{in}},
	}
	var got core.Response
	var gotID core.InteractionID
	m.OnRespond = func(id core.InteractionID, resp core.Response) {
		gotID = id
		got = resp
	}
	tt := ui.NewTester(m.Conversation, 900, 700)
	if !tt.HasText("需要你的确认") || !tt.HasText("全部允许") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click("全部允许"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	if gotID != in.ID || !got.Answered {
		t.Fatalf("response = %+v (id %s)", got, gotID)
	}
	var answer core.ApprovalResponse
	if err := json.Unmarshal(got.Data, &answer); err != nil {
		t.Fatalf("answer: %v", err)
	}
	if len(answer.Decisions) != 1 || !answer.Decisions[0].Allow {
		t.Fatalf("decisions = %+v", answer.Decisions)
	}
}

func TestEmptyThreadShowsPrompt(t *testing.T) {
	draft := ""
	m := &view.Model{Title: "Empty", Draft: &draft, Empty: "还没有消息"}
	tt := ui.NewTester(m.Conversation, 900, 700)
	if !tt.HasText("还没有消息") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	_ = context.Background()
}

func TestComposerModelPicker(t *testing.T) {
	draft := ""
	open := false
	selected := ""
	m := &view.Model{
		Draft: &draft, Mode: "ask", ModelMenuOpen: &open,
		Models: []view.ModelOption{
			{ID: "a", Name: "GPT", Detail: "gpt-x", Active: true},
			{ID: "b", Name: "Claude", Detail: "claude-x"},
		},
		OnModelSelect: func(id string) { selected = id },
	}
	tt := ui.NewTester(m.Home, 900, 700)
	if !tt.HasText("GPT") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click("GPT"); err != nil {
		t.Fatalf("Click trigger: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Claude · claude-x") {
		t.Fatalf("menu texts = %q", tt.Texts())
	}
	if err := tt.Click("Claude · claude-x"); err != nil {
		t.Fatalf("Click option: %v", err)
	}
	tt.Frame()
	if selected != "b" {
		t.Fatalf("selected = %q", selected)
	}
}
