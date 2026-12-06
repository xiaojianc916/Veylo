package view_test

import (
	"context"
	"encoding/json"
	"os"

	"github.com/egoist/mygo/i18n"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/features/conversation/view"
)

func TestMain(m *testing.M) {
	_ = os.Setenv("MYGO_LOCALE", "zh-Hans")
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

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
	for _, want := range []string{"请求批准", "消息", "发送"} {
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
	if !tt.HasText("Claude") {
		t.Fatalf("menu texts = %q", tt.Texts())
	}
	if err := tt.Click("Claude"); err != nil {
		t.Fatalf("Click option: %v", err)
	}
	tt.Frame()
	if selected != "b" {
		t.Fatalf("selected = %q", selected)
	}
}

func TestQuestionCardAnswersWithOption(t *testing.T) {
	draft := ""
	payload, _ := json.Marshal(core.QuestionRequest{Question: "Ship it?", Options: []string{"yes", "no"}})
	in := core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionQuestion, Payload: payload}
	m := &view.Model{Title: "T", Draft: &draft, Projection: session.Projection{Pending: []core.Interaction{in}}}
	var got core.Response
	m.OnRespond = func(_ core.InteractionID, resp core.Response) { got = resp }
	tt := ui.NewTester(m.Conversation, 900, 700)
	if !tt.HasText("需要你的回答") || !tt.HasText("Ship it?") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click("yes"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	var answer core.QuestionResponse
	if err := json.Unmarshal(got.Data, &answer); err != nil || answer.Answer != "yes" {
		t.Fatalf("answer = %+v, %v", answer, err)
	}
}

func TestPlanReviewCardApproves(t *testing.T) {
	draft := ""
	payload, _ := json.Marshal(core.PlanReviewRequest{Plan: "1. read\n2. write"})
	in := core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionPlanReview, Payload: payload}
	m := &view.Model{Title: "T", Draft: &draft, Projection: session.Projection{Pending: []core.Interaction{in}}}
	var got core.Response
	m.OnRespond = func(_ core.InteractionID, resp core.Response) { got = resp }
	tt := ui.NewTester(m.Conversation, 900, 700)
	if !tt.HasText("批准计划") || !tt.HasText("1. read") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click("批准计划"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	var answer core.PlanReviewResponse
	if err := json.Unmarshal(got.Data, &answer); err != nil || !answer.Approved {
		t.Fatalf("answer = %+v, %v", answer, err)
	}
}

func TestNoticeBannerIsNonFatal(t *testing.T) {
	draft := ""
	m := &view.Model{Title: "T", Draft: &draft, Notice: "tool shell is unavailable for model x"}
	tt := ui.NewTester(m.Conversation, 900, 700)
	if !tt.HasText("部分工具不可用") || !tt.HasText("tool shell is unavailable for model x") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestRunningTurnAnnouncesItselfBeforeText checks a turn that has not streamed
// anything yet is visible: without the row the transcript looks unchanged while
// retries back off, which reads as a dropped message.
func TestRunningTurnAnnouncesItselfBeforeText(t *testing.T) {
	draft := ""
	m := &view.Model{Title: "T", Draft: &draft, Busy: true}
	tt := ui.NewTester(m.Conversation, 900, 700)
	if !tt.HasText("正在思考…") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.Live = &session.LiveState{Text: "partial"}
	tt.Frame()
	if tt.HasText("正在思考…") || !tt.HasText("partial") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestElicitationCardAcceptsDefaults checks an MCP server's request becomes a
// card: the message and its fields render, and submitting sends the values back
// as an ElicitationResponse.
func TestElicitationCardAcceptsDefaults(t *testing.T) {
	draft := ""
	payload, _ := json.Marshal(core.ElicitationRequest{
		Server: "fake", Message: "Which name?",
		Fields: []core.ElicitationField{{Name: "name", Title: "Name", Kind: "string", Required: true, Default: "Ada"}},
	})
	in := core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionElicitation, Payload: payload}
	m := &view.Model{
		Title: "T", Draft: &draft, Drafts: view.NewInteractionDrafts(),
		Projection: session.Projection{Pending: []core.Interaction{in}},
	}
	var got core.Response
	m.OnRespond = func(_ core.InteractionID, resp core.Response) { got = resp }
	tt := ui.NewTester(m.Conversation, 900, 700)
	if !tt.HasText("Which name?") || !tt.HasText("MCP 服务器需要这些信息才能继续。") || !tt.HasText("提交") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click("提交"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	var answer core.ElicitationResponse
	if err := json.Unmarshal(got.Data, &answer); err != nil {
		t.Fatalf("answer: %v", err)
	}
	if answer.Action != "accept" || answer.Content["name"] != "Ada" {
		t.Fatalf("answer = %+v", answer)
	}
}

// TestElicitationCardRequiresRequiredFields checks submit stays disabled until
// a required field has a value.
func TestElicitationCardRequiresRequiredFields(t *testing.T) {
	draft := ""
	payload, _ := json.Marshal(core.ElicitationRequest{
		Message: "Which name?",
		Fields:  []core.ElicitationField{{Name: "name", Title: "Name", Required: true}},
	})
	in := core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionElicitation, Payload: payload}
	m := &view.Model{
		Title: "T", Draft: &draft, Drafts: view.NewInteractionDrafts(),
		Projection: session.Projection{Pending: []core.Interaction{in}},
	}
	answered := false
	m.OnRespond = func(core.InteractionID, core.Response) { answered = true }
	tt := ui.NewTester(m.Conversation, 900, 700)
	_ = tt.Click("提交")
	tt.Frame()
	if answered {
		t.Fatal("submit accepted with the required field empty")
	}
}
