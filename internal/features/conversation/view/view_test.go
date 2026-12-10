package view_test

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"

	"github.com/egoist/mygo/i18n"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/uitest"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/contract"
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
	m := view.NewModel()
	m.Mode.Set("ask")
	tt := uitest.New(t, m.Home, 900, 700)
	for _, want := range []string{"请求批准", "消息", "发送"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestConversationRendersMessagesToolsAndLive(t *testing.T) {
	call := core.ToolCall{ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{"path":"a"}`)}
	result := core.ToolResult{CallID: call.ID, Content: []core.Part{{Kind: core.PartText, Text: "file body"}}}
	m := view.NewModel()
	m.Title.Set("Test thread")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{
		Messages: []core.Message{
			{Role: core.RoleUser, ID: "u1", Parts: []core.Part{{Kind: core.PartText, Text: "hello there"}}},
			{Role: core.RoleAssistant, ID: "a1", Parts: []core.Part{
				{Kind: core.PartText, Text: "reading the file"},
				{Kind: core.PartToolCall, Call: &call},
				{Kind: core.PartToolResult, Result: &result},
			}},
			{Role: core.RoleAssistant, ID: "a2", Parts: []core.Part{{Kind: core.PartText, Text: "all done"}}},
		},
	})
	m.Live.Set(&session.LiveState{Text: "streaming tail"})
	m.Busy.Set(false)
	tt := uitest.New(t, m.Conversation, 900, 700)
	for _, want := range []string{"Test thread", "hello there", "reading the file", "读取", "已执行", "all done"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestInteractionCardAnswers(t *testing.T) {
	in := approvalInteraction(t)
	m := view.NewModel()
	m.Title.Set("T")
	m.Projection.Set(session.Projection{Pending: []core.Interaction{in}})
	var got core.Response
	var gotID core.InteractionID
	m.OnRespond = func(id core.InteractionID, resp core.Response) {
		gotID = id
		got = resp
	}
	tt := uitest.New(t, m.Conversation, 900, 700)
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

// TestTimelineScrollsFromEitherGutter is the layout contract behind the
// timeline: the scroll container spans the whole card, so a wheel in either
// side gutter moves the transcript, not only in the centered reading column.
func TestTimelineScrollsFromEitherGutter(t *testing.T) {
	m := view.NewModel()
	var msgs []core.Message
	for i := 0; i < 40; i++ {
		n := strconv.Itoa(i)
		msgs = append(msgs,
			core.Message{Role: core.RoleUser, ID: "u" + n, Parts: []core.Part{{Kind: core.PartText, Text: "question " + n}}},
			core.Message{Role: core.RoleAssistant, ID: "a" + n, Parts: []core.Part{{Kind: core.PartText, Text: strings.Repeat("answer ", 20)}}},
		)
	}
	m.Projection.Set(session.Projection{Messages: msgs})
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	if m.Scroll.Y()+1 < m.Scroll.MaxY() {
		t.Fatal("list did not start at its end")
	}
	tt.Scroll(ui.Point{X: 40, Y: 300}, 0, -240)
	tt.Frame()
	if m.Scroll.Y()+1 >= m.Scroll.MaxY() {
		t.Fatal("the left gutter did not scroll the timeline")
	}
	m.Scroll.ScrollTo(0, m.Scroll.MaxY())
	tt.Frame()
	tt.Scroll(ui.Point{X: 860, Y: 300}, 0, -240)
	tt.Frame()
	if m.Scroll.Y()+1 >= m.Scroll.MaxY() {
		t.Fatal("the right gutter did not scroll the timeline")
	}
}

func TestEmptyThreadShowsPrompt(t *testing.T) {
	m := view.NewModel()
	m.Title.Set("Empty")
	m.Empty.Set("还没有消息")
	tt := uitest.New(t, m.Conversation, 900, 700)
	if !tt.HasText("还没有消息") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

func TestComposerModelPicker(t *testing.T) {
	selected := ""
	m := view.NewModel()
	m.Mode.Set("ask")
	m.Models.Set([]view.ModelOption{
		{ID: "a", Name: "GPT", Detail: "gpt-x", Active: true},
		{ID: "b", Name: "Claude", Detail: "claude-x"},
	})
	m.OnModelSelect = func(id string) { selected = id }
	tt := uitest.New(t, m.Home, 900, 700)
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
	payload, _ := json.Marshal(core.QuestionRequest{Question: "Ship it?", Options: []string{"yes", "no"}})
	in := core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionQuestion, Payload: payload}
	m := view.NewModel()
	m.Title.Set("T")
	m.Projection.Set(session.Projection{Pending: []core.Interaction{in}})
	var got core.Response
	m.OnRespond = func(_ core.InteractionID, resp core.Response) { got = resp }
	tt := uitest.New(t, m.Conversation, 900, 700)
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
	payload, _ := json.Marshal(core.PlanReviewRequest{Plan: "1. read\n2. write"})
	in := core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionPlanReview, Payload: payload}
	m := view.NewModel()
	m.Title.Set("T")
	m.Projection.Set(session.Projection{Pending: []core.Interaction{in}})
	var got core.Response
	m.OnRespond = func(_ core.InteractionID, resp core.Response) { got = resp }
	tt := uitest.New(t, m.Conversation, 900, 700)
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
	m := view.NewModel()
	m.Title.Set("T")
	m.Notice.Set("tool shell is unavailable for model x")
	tt := uitest.New(t, m.Conversation, 900, 700)
	if !tt.HasText("部分工具不可用") || !tt.HasText("tool shell is unavailable for model x") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestRunningTurnAnnouncesItselfBeforeText checks a turn that has not streamed
// anything yet is visible: without the row the transcript looks unchanged while
// retries back off, which reads as a dropped message.
func TestRunningTurnAnnouncesItselfBeforeText(t *testing.T) {
	m := view.NewModel()
	m.Title.Set("T")
	m.Busy.Set(true)
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	if !tt.HasText("工作中") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.Live.Set(&session.LiveState{Text: "partial"})
	// The list lays out what changed one frame after the signal does.
	tt.Frame()
	tt.Frame()
	if tt.HasText("工作中") || !tt.HasText("partial") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestElicitationCardAcceptsDefaults checks an MCP server's request becomes a
// card: the message and its fields render, and submitting sends the values back
// as an ElicitationResponse.
func TestElicitationCardAcceptsDefaults(t *testing.T) {
	payload, _ := json.Marshal(core.ElicitationRequest{
		Server: "fake", Message: "Which name?",
		Fields: []core.ElicitationField{{Name: "name", Title: "Name", Kind: "string", Required: true, Default: "Ada"}},
	})
	in := core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionElicitation, Payload: payload}
	m := view.NewModel()
	m.Title.Set("T")
	m.Projection.Set(session.Projection{Pending: []core.Interaction{in}})
	var got core.Response
	m.OnRespond = func(_ core.InteractionID, resp core.Response) { got = resp }
	tt := uitest.New(t, m.Conversation, 900, 700)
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
	payload, _ := json.Marshal(core.ElicitationRequest{
		Message: "Which name?",
		Fields:  []core.ElicitationField{{Name: "name", Title: "Name", Required: true}},
	})
	in := core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionElicitation, Payload: payload}
	m := view.NewModel()
	m.Title.Set("T")
	m.Projection.Set(session.Projection{Pending: []core.Interaction{in}})
	answered := false
	m.OnRespond = func(core.InteractionID, core.Response) { answered = true }
	tt := uitest.New(t, m.Conversation, 900, 700)
	_ = tt.Click("提交")
	tt.Frame()
	if answered {
		t.Fatal("submit accepted with the required field empty")
	}
}

// TestComposerStopTakesTheSendSlot keeps the stop control in the composer's
// submit corner: the idle composer shows send, a running turn shows stop in
// that same slot, and the header carries no stop of its own.
func TestComposerStopTakesTheSendSlot(t *testing.T) {
	build := func(busy bool) (view.Model, *ui.Tester, *int) {
		m := view.NewModel()
		m.Title.Set("Test thread")
		m.Mode.Set("ask")
		m.ModelName.Set("fake")
		m.Projection.Set(session.Projection{Messages: []core.Message{
			{Role: core.RoleUser, ID: "u1", Parts: []core.Part{{Kind: core.PartText, Text: "hello there"}}},
		}})
		stopped := 0
		m.OnStop = func() { stopped++ }
		m.Busy.Set(busy)
		return m, uitest.New(t, m.Conversation, 900, 700), &stopped
	}

	_, idle, _ := build(false)
	if !idle.HasText("发送") || idle.HasText("停止") {
		t.Fatalf("idle texts = %q", idle.Texts())
	}

	m, running, stopped := build(true)
	if !running.HasText("停止") || running.HasText("发送") {
		t.Fatalf("running texts = %q", running.Texts())
	}
	// The composer is the card's bottom dock; the header is its top strip.
	at, ok := running.Find("停止")
	if !ok || at.Y < 500 {
		t.Fatalf("stop control at %+v (found %v), want it in the composer", at, ok)
	}
	if err := running.Click("停止"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	running.Frame()
	if *stopped != 1 {
		t.Fatalf("OnStop calls = %d, want 1", *stopped)
	}
	// A stopped turn falls back to the submit control.
	m.Busy.Set(false)
	running.Frame()
	if !running.HasText("发送") || running.HasText("停止") {
		t.Fatalf("after stop texts = %q", running.Texts())
	}
}

// TestComposerEnterSends checks the editor's key contract: a bare Enter sends
// the draft and clears it, while the Shift and Ctrl forms keep the editor's
// newline so a message can still be built up over lines.
func TestComposerEnterSends(t *testing.T) {
	var sent []string
	m := view.NewModel()
	m.Title.Set("Test thread")
	m.OnSend = func(text string) { sent = append(sent, text) }
	tt := uitest.New(t, m.Conversation, 900, 700)
	if err := tt.Focus("消息"); err != nil {
		t.Fatalf("Focus: %v", err)
	}
	tt.Type("hello there")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(sent) != 1 || sent[0] != "hello there" {
		t.Fatalf("sent = %q", sent)
	}
	if m.Draft.Get() != "" {
		t.Fatalf("draft after send = %q", m.Draft.Get())
	}
	if tt.HasText("hello there") {
		t.Fatalf("the editor kept the sent text: %q", tt.Texts())
	}

	tt.Type("line one")
	for _, mods := range []ui.Modifiers{ui.Shift, ui.Ctrl} {
		tt.Key(mods, ui.KeyEnter)
		tt.Frame()
		if len(sent) != 1 {
			t.Fatalf("%v+Enter sent %q", mods, sent)
		}
		if !strings.HasSuffix(m.Draft.Get(), "\n") {
			t.Fatalf("%v+Enter draft = %q, want a newline", mods, m.Draft.Get())
		}
	}
}

// TestComposerEnterTakesSuggestion keeps Enter from sending a half-typed slash
// command: while the popup lists candidates it takes the first one instead.
func TestComposerEnterTakesSuggestion(t *testing.T) {
	var sent []string
	ran := 0
	m := view.NewModel()
	m.Title.Set("Test thread")
	m.OnSend = func(text string) { sent = append(sent, text) }
	m.Slash = func(prefix string) []contract.SlashCommand {
		return []contract.SlashCommand{{Name: "stop", Description: "stop the turn", Action: func() { ran++ }}}
	}
	tt := uitest.New(t, m.Conversation, 900, 700)
	if err := tt.Focus("消息"); err != nil {
		t.Fatalf("Focus: %v", err)
	}
	tt.Type("/st")
	tt.Frame()
	if !tt.HasText("/stop") {
		t.Fatalf("no suggestion popup: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(sent) != 0 {
		t.Fatalf("Enter sent the half-typed command: %q", sent)
	}
	if ran != 1 {
		t.Fatalf("suggestion action runs = %d, want 1", ran)
	}
}

func TestComposerModelSelectorPages(t *testing.T) {
	effort := ""
	selected := ""
	m := view.NewModel()
	m.Mode.Set("ask")
	m.ModelPane.Set("band")
	m.ModelEffortIdx.Set(2)
	m.ModelBand.Set("High")
	m.Models.Set([]view.ModelOption{
		{ID: "ds", Name: "DeepSeek-V4.1-Flash", Active: true,
			Efforts: []string{"none", "low", "high", "max"}},
		{ID: "glm", Name: "GLM-5.2", Efforts: []string{"high", "xhigh"}},
	})
	m.OnModelSelect = func(id string) { selected = id }
	m.OnModelEffort = func(e string) { effort = e }
	tt := uitest.New(t, m.Home, 900, 700)
	if err := tt.Click("选择模型"); err != nil {
		t.Fatalf("Click chip: %v", err)
	}
	tt.Frame()
	if !m.ModelMenuOpen.Get() || m.ModelPane.Get() != "band" {
		t.Fatalf("after open: open=%v pane=%q", m.ModelMenuOpen.Get(), m.ModelPane.Get())
	}
	head, ok := tt.AccessByRole(ui.RoleButton, "DeepSeek-V4.1-Flash")
	if !ok {
		t.Fatalf("no head button: %+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: head.Bounds.X + head.Bounds.W/2, Y: head.Bounds.Y + head.Bounds.H/2})
	tt.Frame()
	if m.ModelPane.Get() != "list" {
		t.Fatalf("after head click: pane=%q", m.ModelPane.Get())
	}
	if !tt.HasText("GLM-5.2") {
		t.Fatalf("list texts = %q", tt.Texts())
	}
	// The list replaces the effort page; the rail must not stay above it.
	if rail, ok := tt.AccessByRole(ui.RoleSlider, "推理档位"); ok {
		t.Fatalf("effort rail still shown on the list page: %+v", rail.Bounds)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !m.ModelMenuOpen.Get() || m.ModelPane.Get() != "band" {
		t.Fatalf("after escape: open=%v pane=%q", m.ModelMenuOpen.Get(), m.ModelPane.Get())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if m.ModelMenuOpen.Get() {
		t.Fatal("escape on the rail did not close the card")
	}

	// The rail is a discrete slider: a click at its far end picks the last
	// level.
	if err := tt.Click("选择模型"); err != nil {
		t.Fatalf("reopen chip: %v", err)
	}
	tt.Frame()
	rail, ok := tt.AccessByRole(ui.RoleSlider, "推理档位")
	if !ok {
		t.Fatalf("no rail: %+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: rail.Bounds.X + rail.Bounds.W - 2, Y: rail.Bounds.Y + rail.Bounds.H/2})
	tt.Frame()
	if effort != "max" || m.ModelEffortIdx.Get() != 3 {
		t.Fatalf("rail pick: effort=%q idx=%v", effort, m.ModelEffortIdx.Get())
	}

	// A model row chooses and closes the card.
	head, ok = tt.AccessByRole(ui.RoleButton, "DeepSeek-V4.1-Flash")
	if !ok {
		t.Fatalf("no head button: %+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: head.Bounds.X + head.Bounds.W/2, Y: head.Bounds.Y + head.Bounds.H/2})
	tt.Frame()
	if err := tt.Click("GLM-5.2"); err != nil {
		t.Fatalf("Click model: %v", err)
	}
	tt.Frame()
	if selected != "glm" || m.ModelMenuOpen.Get() {
		t.Fatalf("choice: selected=%q open=%v", selected, m.ModelMenuOpen.Get())
	}
}

// TestLiveTextDeduplicatesCommittedText covers the duplicated paragraphs a
// stream showed: LiveState accumulates the turn's text across steps, so once a
// step was committed the live block repeated it under the transcript. The live
// row must show only what is not already a message.
func TestLiveTextDeduplicatesCommittedText(t *testing.T) {
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "go"}}},
		{ID: "a1", Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartText, Text: "first step. "}}},
	}})
	m.Busy.Set(true)
	m.Live.Set(&session.LiveState{Text: "first step. second step"})
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	if got := strings.Count(joined, "first step."); got != 1 {
		t.Fatalf("committed text shown %d times, want 1: %q", got, joined)
	}
	if !tt.HasText("second step") {
		t.Fatalf("live tail missing: %q", joined)
	}
}

// TestLiveRowFollowsStreamingTokens checks the live row keeps following its
// source: each update must show the new text without the row being rebuilt.
func TestLiveRowFollowsStreamingTokens(t *testing.T) {
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Busy.Set(true)
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	m.Live.Set(&session.LiveState{Text: "alpha"})
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("alpha") {
		t.Fatalf("first token missing: %q", tt.Texts())
	}
	m.Live.Set(&session.LiveState{Text: "alpha beta"})
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("alpha beta") {
		t.Fatalf("followed text missing: %q", tt.Texts())
	}
}

// TestToolStatusClearsWhenTurnEnds covers a row left saying 执行中 after the
// answer finished: the status text binds to the busy state, so it must follow
// it even when the row itself stays mounted.
func TestToolStatusClearsWhenTurnEnds(t *testing.T) {
	call := core.ToolCall{ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{"path":"a"}`)}
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{Role: core.RoleAssistant, ID: "a1", Parts: []core.Part{{Kind: core.PartToolCall, Call: &call}}},
	}})
	m.Busy.Set(true)
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	if !tt.HasText("执行中") {
		t.Fatalf("running status missing: %q", tt.Texts())
	}
	m.Busy.Set(false)
	tt.Frame()
	if tt.HasText("执行中") {
		t.Fatalf("tool row still says running after the turn ended: %q", tt.Texts())
	}
}

// TestStreamingKeepsTheViewAtTheEnd checks growing live text keeps following
// its end; a stream that leaves the view behind shows only the first lines of
// the answer while the model is still writing.
func TestStreamingKeepsTheViewAtTheEnd(t *testing.T) {
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	var msgs []core.Message
	for i := 0; i < 20; i++ {
		n := strconv.Itoa(i)
		msgs = append(msgs,
			core.Message{Role: core.RoleUser, ID: "u" + n, Parts: []core.Part{{Kind: core.PartText, Text: "question " + n}}},
			core.Message{Role: core.RoleAssistant, ID: "a" + n, Parts: []core.Part{{Kind: core.PartText, Text: strings.Repeat("answer ", 30)}}},
		)
	}
	m.Projection.Set(session.Projection{Messages: msgs})
	m.Busy.Set(true)
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	if m.Scroll.Y()+1 < m.Scroll.MaxY() {
		t.Fatal("list did not start at its end")
	}
	for i := 1; i <= 6; i++ {
		m.Live.Set(&session.LiveState{Text: strings.Repeat("growing line ", 20*i)})
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	if m.Scroll.Y()+1 < m.Scroll.MaxY() {
		t.Fatalf("streaming left the view at %v of %v", m.Scroll.Y(), m.Scroll.MaxY())
	}
}
