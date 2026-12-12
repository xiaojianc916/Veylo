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

	"veylo/internal/ui/theme"
	"veylo/internal/ui/uitest"

	"veylo/assets"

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
	call := core.ToolCall{ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{"file_path":"a"}`)}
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
	// ZCode folds the process of a finished turn behind its work-status line:
	// the answer stays out, the tool and thought rows do not.
	for _, want := range []string{"Test thread", "hello there", "已处理", "all done"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("reading the file") {
		t.Fatalf("the folded process shows before its line is opened: %q", tt.Texts())
	}
	if err := tt.Click("已处理"); err != nil {
		t.Fatalf("Click work status: %v", err)
	}
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"reading the file", "已读取"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q after opening the process in %q", want, tt.Texts())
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
	// ZCode keeps the running indicator to the end of the turn, beside the
	// text still streaming.
	if !tt.HasText("工作中") || !tt.HasText("partial") {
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
	call := core.ToolCall{ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{"file_path":"a"}`)}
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
	if !tt.HasText("正在读取") {
		t.Fatalf("running status missing: %q", tt.Texts())
	}
	m.Busy.Set(false)
	tt.Frame()
	tt.Frame()
	if tt.HasText("正在读取") {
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

// TestConsecutiveWorkGroupsUnderOneLine covers ZCode's summary group: two or
// more consecutive tool rows fold under one line that counts what they did,
// and the rows come back when the line is opened.
func TestConsecutiveWorkGroupsUnderOneLine(t *testing.T) {
	call := func(command string) *core.ToolCall {
		return &core.ToolCall{ID: core.NewCallID(), Name: "shell", Args: json.RawMessage(`{"command":` + strconvQuote(command) + `}`)}
	}
	first, second := call("go build ./..."), call("go test ./...")
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "build it"}}},
		{ID: "a1", Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartToolCall, Call: first},
			{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: first.ID, Content: []core.Part{{Kind: core.PartText, Text: "ok"}}}},
			{Kind: core.PartToolCall, Call: second},
			{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: second.ID, Content: []core.Part{{Kind: core.PartText, Text: "ok"}}}},
		}},
		{ID: "a2", Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartText, Text: "both pass"}}},
	}})
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	if !tt.HasText("已处理") || tt.HasText("go build ./...") {
		t.Fatalf("the finished turn did not fold its process: %q", tt.Texts())
	}
	if err := tt.Click("已处理"); err != nil {
		t.Fatalf("open the process: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("已执行 2 命令") {
		t.Fatalf("summary group missing: %q", tt.Texts())
	}
	if tt.HasText("go build ./...") {
		t.Fatalf("grouped rows show before the group opens: %q", tt.Texts())
	}
	if err := tt.Click("已执行 2 命令"); err != nil {
		t.Fatalf("open the group: %v", err)
	}
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"go build ./...", "go test ./..."} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q after opening the group in %q", want, tt.Texts())
		}
	}
}

// TestRunningTurnCountsItsSeconds covers ZCode's running indicator: the work
// in progress shows "工作中" with the seconds the turn has run, and the count
// follows the clock.
func TestRunningTurnCountsItsSeconds(t *testing.T) {
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, CreatedAt: time.Unix(1_000_000, 0), Parts: []core.Part{{Kind: core.PartText, Text: "go"}}},
	}})
	m.Busy.Set(true)
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("工作中") || !tt.HasText("0 秒") {
		t.Fatalf("running indicator missing: %q", tt.Texts())
	}
	tt.Advance(3 * time.Second)
	tt.Frame()
	if !tt.HasText("3 秒") {
		t.Fatalf("clock did not count: %q", tt.Texts())
	}
}

// TestFinishedTurnWritesItsWorkedDuration covers the work-status line's
// wording: a finished turn with timestamps says how long it ran.
func TestFinishedTurnWritesItsWorkedDuration(t *testing.T) {
	start := time.Now().Add(-95 * time.Second)
	m := view.NewModel()
	m.Title.Set("T")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, CreatedAt: start, Parts: []core.Part{{Kind: core.PartText, Text: "go"}}},
		{ID: "a1", Role: core.RoleAssistant, CreatedAt: start.Add(95 * time.Second), Parts: []core.Part{{Kind: core.PartText, Text: "done"}}},
	}})
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	if !tt.HasText("已工作 1 分 35 秒") {
		t.Fatalf("work status missing: %q", tt.Texts())
	}
}

// strconvQuote formats a string as a JSON string value.
func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// TestTimelineTurnStackMatchesZCode locks ZCode's turn stack: 40 DIP header,
// pt-14 above the user bubble, a 47 DIP bubble, gap-5 to the work-status
// line, pb-2 plus its hairline, gap-5 to the answer, and the 24 DIP gutters.
func TestTimelineTurnStackMatchesZCode(t *testing.T) {
	at := time.Unix(1_000_000, 0)
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, CreatedAt: at, Parts: []core.Part{{Kind: core.PartText, Text: "count it"}}},
		{ID: "a1", Role: core.RoleAssistant, CreatedAt: at.Add(8 * time.Second), Parts: []core.Part{
			{Kind: core.PartText, Text: "the answer"},
		}},
	}})
	tt := uitest.New(t, m.Conversation, 1200, 900)
	tt.Frame()
	status, ok := tt.Find("已工作 8 秒")
	if !ok {
		t.Fatalf("work status missing: %q", tt.Texts())
	}
	if status.X != 48 || status.Y != 163 || status.H != 21 {
		t.Fatalf("work status at %+v, want x 48, y 163, h 21", status)
	}
	answer, ok := tt.Find("the answer")
	if !ok {
		t.Fatalf("answer missing: %q", tt.Texts())
	}
	if answer.X != 48 || answer.Y != 213 {
		t.Fatalf("answer at %+v, want x 48, y 213", answer)
	}
}

// TestSummaryGroupAlignsRowsWithStatistics covers the group's left rule:
// ZCode's rule is drawn without taking layout space, so the rows inside start
// on the same x as the statistics that head the group.
func TestSummaryGroupAlignsRowsWithStatistics(t *testing.T) {
	call := func(command string) *core.ToolCall {
		return &core.ToolCall{ID: core.NewCallID(), Name: "shell", Args: json.RawMessage(`{"command":` + strconvQuote(command) + `}`)}
	}
	first, second := call("go build ./..."), call("go test ./...")
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "build it"}}},
		{ID: "a1", Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartToolCall, Call: first},
			{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: first.ID, Content: []core.Part{{Kind: core.PartText, Text: "ok"}}}},
			{Kind: core.PartToolCall, Call: second},
			{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: second.ID, Content: []core.Part{{Kind: core.PartText, Text: "ok"}}}},
		}},
		{ID: "a2", Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartText, Text: "both pass"}}},
	}})
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	if err := tt.Click("已处理"); err != nil {
		t.Fatalf("open the process: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if err := tt.Click("已执行 2 命令"); err != nil {
		t.Fatalf("open the group: %v", err)
	}
	tt.Frame()
	tt.Frame()
	stats, ok := tt.Find("已执行 2 命令")
	if !ok {
		t.Fatalf("statistics missing: %q", tt.Texts())
	}
	row, ok := tt.Find("已执行")
	if !ok {
		t.Fatalf("grouped row missing: %q", tt.Texts())
	}
	// The group's trigger starts at the column edge, its statistics text 16+8
	// DIP in (the icon and the gap). The rows start on that same x because the
	// rule takes no space: 24 + 8 + 1 + 15 = 48.
	if stats.X != 24 {
		t.Fatalf("group trigger at %.1f, want the column edge 24", stats.X)
	}
	if row.X != 48 {
		t.Fatalf("grouped row starts at %.1f, want 48 where the statistics text does", row.X)
	}
}

// TestTurnsStandZCodeApart covers the stack between two turns: the finished
// turn's pb-5 adds to the next turn's pt-14, so their rows stand 76 DIP apart
// (the user bubble 234+76 below the previous answer's line).
func TestTurnsStandZCodeApart(t *testing.T) {
	at := time.Unix(1_000_000, 0)
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, CreatedAt: at, Parts: []core.Part{{Kind: core.PartText, Text: "first question"}}},
		{ID: "a1", Role: core.RoleAssistant, CreatedAt: at.Add(8 * time.Second), Parts: []core.Part{{Kind: core.PartText, Text: "first answer"}}},
		{ID: "u2", Role: core.RoleUser, CreatedAt: at.Add(20 * time.Second), Parts: []core.Part{{Kind: core.PartText, Text: "second question"}}},
		{ID: "a3", Role: core.RoleAssistant, CreatedAt: at.Add(23 * time.Second), Parts: []core.Part{{Kind: core.PartText, Text: "second answer"}}},
	}})
	tt := uitest.New(t, m.Conversation, 1100, 900)
	tt.Frame()
	first, ok := tt.Find("已工作 8 秒")
	if !ok {
		t.Fatalf("first work status missing: %q", tt.Texts())
	}
	second, ok := tt.Find("已工作 3 秒")
	if !ok {
		t.Fatalf("second work status missing: %q", tt.Texts())
	}
	firstAnswer, ok := tt.Find("first answer")
	if !ok {
		t.Fatalf("first answer missing: %q", tt.Texts())
	}
	// 163 + 21 + 8 + 1 + 20 = the first answer at 213.
	if first.Y != 163 || firstAnswer.Y != 213 {
		t.Fatalf("first turn at y %.1f/%.1f, want 163/213", first.Y, firstAnswer.Y)
	}
	// 213 + 21 (the answer) + 4 (its action row's gap) + 28 (the row) +
	// 20 (pb-5) + 56 (pt-14) + 47 (bubble) + 20.
	if second.Y != 409 {
		t.Fatalf("second work status at y %.1f, want 409", second.Y)
	}
}

// TestTurnNavigatorShowsAndShiftsTheTranscript covers ZCode's turn rail: two
// questions and a wide enough transcript put a 24 DIP rail at the left, and
// the transcript keeps 12 DIP clear of it.
func TestTurnNavigatorShowsAndShiftsTheTranscript(t *testing.T) {
	at := time.Unix(1_000_000, 0)
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, CreatedAt: at, Parts: []core.Part{{Kind: core.PartText, Text: "first question"}}},
		{ID: "a1", Role: core.RoleAssistant, CreatedAt: at.Add(3 * time.Second), Parts: []core.Part{{Kind: core.PartText, Text: "first answer"}}},
		{ID: "u2", Role: core.RoleUser, CreatedAt: at.Add(20 * time.Second), Parts: []core.Part{{Kind: core.PartText, Text: "second question"}}},
		{ID: "a3", Role: core.RoleAssistant, CreatedAt: at.Add(23 * time.Second), Parts: []core.Part{{Kind: core.PartText, Text: "second answer"}}},
	}})
	tt := uitest.New(t, m.Conversation, 900, 620)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("跳到第 1 个问题"); !ok {
		t.Fatalf("no turn rail: %q", tt.Texts())
	}
	if _, ok := tt.Find("跳到第 2 个问题"); !ok {
		t.Fatalf("rail missed the second question: %q", tt.Texts())
	}
	status, ok := tt.Find("已工作 3 秒")
	if !ok {
		t.Fatalf("no work status: %q", tt.Texts())
	}
	// The list starts 12 DIP in and pads 24: 12 + 24.
	if status.X != 36 {
		t.Fatalf("transcript at x %.1f, want 36 beside the rail", status.X)
	}
}

// TestTurnNavigatorRidgeAndJump covers the rail's pointer ridge and its jump:
// hovering an entry raises it to 2.6× the 12 DIP tick, and a click scrolls the
// transcript to that question.
func TestTurnNavigatorRidgeAndJump(t *testing.T) {
	at := time.Unix(1_000_000, 0)
	var msgs []core.Message
	for i := 0; i < 6; i++ {
		id := strconv.Itoa(i)
		msgs = append(msgs,
			core.Message{ID: "u" + id, Role: core.RoleUser, CreatedAt: at.Add(time.Duration(i) * time.Minute),
				Parts: []core.Part{{Kind: core.PartText, Text: "question " + id}}},
			core.Message{ID: "a" + id, Role: core.RoleAssistant, CreatedAt: at.Add(time.Duration(i)*time.Minute + 3*time.Second),
				Parts: []core.Part{{Kind: core.PartText, Text: strings.Repeat("answer ", 40)}}},
		)
	}
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	theme.Enter(theme.NewResolver(reg).Resolve(theme.Inputs{Mode: theme.ModeLight}))
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: msgs})
	tt := uitest.New(t, m.Conversation, 900, 500)
	tt.Frame()
	tt.Frame()
	entry, ok := tt.Find("跳到第 3 个问题")
	if !ok {
		t.Fatalf("no third rail entry: %q", tt.Texts())
	}
	before := m.Scroll.Y()
	tt.Hover("跳到第 3 个问题")
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if m.NavHover.Peek() != 2 {
		t.Fatalf("pointer did not raise entry 3: hover = %d", m.NavHover.Peek())
	}
	// ZCode scales the peak to 2.6 but caps the transform at 2, so the 12 DIP
	// tick shows 24 DIP, filling the rail's width.
	img := tt.Image()
	dist := func(d int) int {
		if d < 0 {
			return -d
		}
		return d
	}
	wide := 0
	for dy := 0; dy < int(entry.H); dy++ {
		bg := img.RGBAAt(5, int(entry.Y)+dy)
		row := 0
		for x := 6; x < 36; x++ {
			c := img.RGBAAt(x, int(entry.Y)+dy)
			if dist(int(c.R)-int(bg.R))+dist(int(c.G)-int(bg.G))+dist(int(c.B)-int(bg.B)) > 40 {
				row++
			}
		}
		if row > wide {
			wide = row
		}
	}
	if wide < 22 || wide > 26 {
		t.Fatalf("hovered tick %d DIP wide in %+v, want the 24 DIP peak", wide, entry)
	}
	if err := tt.Click("跳到第 3 个问题"); err != nil {
		t.Fatalf("Click rail entry: %v", err)
	}
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if m.Scroll.Y() >= before {
		t.Fatalf("rail click did not scroll: y %.1f -> %.1f", before, m.Scroll.Y())
	}
}

// TestLongToolTargetKeepsTheKindWordWhole covers the kind word beside a long
// command: ZCode's label never shrinks or wraps, so a 300 character command
// truncates and "已执行" stays on one 21 DIP line.
func TestLongToolTargetKeepsTheKindWordWhole(t *testing.T) {
	command := strings.Repeat("Get-ChildItem -Recurse -File -Force | Where-Object { $_.Name -match 'x' } ", 4)
	call := &core.ToolCall{ID: core.NewCallID(), Name: "shell", Args: json.RawMessage(`{"command":` + strconvQuote(command) + `}`)}
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "count it"}}},
		{ID: "a1", Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartToolCall, Call: call},
			{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: call.ID, Content: []core.Part{{Kind: core.PartText, Text: "ok"}}}},
		}},
	}})
	tt := uitest.New(t, m.Conversation, 640, 700)
	tt.Frame()
	tt.Frame()
	label, ok := tt.Find("已执行")
	if !ok {
		t.Fatalf("kind label missing: %q", tt.Texts())
	}
	// The trigger spans the row; its 21 DIP height is the label's one line.
	if label.H != 21 {
		t.Fatalf("kind label row %+v, want one 21 DIP line", label)
	}
}

// TestFoldedAnswerKeepsEveryParagraph covers the fold's cut: an answer written
// as several Markdown blocks is one answer part, and folding the process must
// leave all of it visible, not only its last paragraph.
func TestFoldedAnswerKeepsEveryParagraph(t *testing.T) {
	call := &core.ToolCall{ID: core.NewCallID(), Name: "shell", Args: json.RawMessage(`{"command":"git ls-files"}`)}
	m := view.NewModel()
	m.Title.Set("T")
	m.Mode.Set("auto")
	m.ModelName.Set("fake")
	m.Projection.Set(session.Projection{Messages: []core.Message{
		{ID: "u1", Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "count it"}}},
		{ID: "a1", Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartText, Text: "first paragraph\n\nsecond paragraph\n\nthird paragraph"},
			{Kind: core.PartToolCall, Call: call},
			{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: call.ID, Content: []core.Part{{Kind: core.PartText, Text: "ok"}}}},
			{Kind: core.PartText, Text: "the answer one\n\nthe answer two\n\nthe answer three"},
		}},
	}})
	tt := uitest.New(t, m.Conversation, 900, 700)
	tt.Frame()
	if tt.HasText("git ls-files") {
		t.Fatalf("the work did not fold: %q", tt.Texts())
	}
	// The last answer part is whole: all three of its paragraphs stay out.
	for _, want := range []string{"the answer one", "the answer two", "the answer three"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q after folding in %q", want, tt.Texts())
		}
	}
	// The earlier text before the tool is history, folded with it.
	if tt.HasText("first paragraph") {
		t.Fatalf("the earlier text did not fold: %q", tt.Texts())
	}
	// Opening the process brings the earlier text back.
	if err := tt.Click("已处理"); err != nil {
		t.Fatalf("open the process: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("first paragraph") || !tt.HasText("git ls-files") {
		t.Fatalf("the process did not come back: %q", tt.Texts())
	}
}
