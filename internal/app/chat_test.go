package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"veylo/internal/ui/uitest"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/session"
	"veylo/internal/base/bus"
	"veylo/internal/base/setting"
	"veylo/internal/contract"
	"veylo/internal/features/automation"
	"veylo/internal/features/models"
	"veylo/internal/features/preferences"
	"veylo/internal/kit/id"
)

// scriptedStream is a fake model response.
type scriptedStream struct {
	chunks []llm.Chunk
	pos    int
}

func (s *scriptedStream) Recv() (llm.Chunk, error) {
	if s.pos >= len(s.chunks) {
		return llm.Chunk{}, io.EOF
	}
	chunk := s.chunks[s.pos]
	s.pos++
	return chunk, nil
}

func (s *scriptedStream) Close() error { return nil }

type chatProvider struct{ replies []string }

func (p *chatProvider) Family() llm.Family { return core.FamilyOpenAIChat }

func (p *chatProvider) Models(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "fake"}}, nil
}

func (p *chatProvider) Stream(context.Context, llm.Request) (llm.Stream, error) {
	text := "reply"
	if len(p.replies) > 0 {
		text = p.replies[0]
		p.replies = p.replies[1:]
	}

	return &scriptedStream{chunks: []llm.Chunk{{Kind: llm.StreamText, Text: text}}}, nil
}

// failingProvider refuses the first model call, which is how a rate limit or
// a missing credential reaches the turn.
type failingProvider struct{ err error }

func (p *failingProvider) Family() llm.Family { return core.FamilyOpenAIChat }

func (p *failingProvider) Models(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "fake"}}, nil
}

func (p *failingProvider) Stream(context.Context, llm.Request) (llm.Stream, error) {
	return nil, p.err
}

func TestFailedTurnIsShownInTheConversation(t *testing.T) {
	a := newTestApp(t)
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return &failingProvider{err: &llm.APIError{
			Status: 429, Code: "all_accounts_resting",
			Message: "every account is cooling down",
		}}, llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	a.router.Push("/chat")
	a.sendChat("hello")

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if a.chat.View.Thread != "" && !a.chat.View.Projection.Peek().Running &&
			a.chat.View.Projection.Peek().TurnStatus == "failed" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.chat.View.Projection.Peek().TurnStatus != "failed" {
		t.Fatalf("turn outcome = %q / %q", a.chat.View.Projection.Peek().TurnStatus, a.chat.View.Projection.Peek().TurnReason)
	}

	// The failure must reach the conversation, not just the event log.
	tt := uitest.New(t, a.View(), 1200, 800)
	if !tt.HasText("无法继续") || !tt.HasText("every account is cooling down") {
		t.Fatalf("conversation texts = %q", tt.Texts())
	}
}

func TestChatHomeUsesTheNewRuntime(t *testing.T) {
	a := newTestApp(t)
	if a.conv == nil {
		t.Fatal("conversation module was not initialized")
	}
	a.router.Push("/chat")
	tt := uitest.New(t, a.View(), 1200, 800)
	if !tt.HasText("请求批准") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	// The default test profile has no API key, so the page explains what is
	// missing instead of failing later.
	if !tt.HasText("API Key") {
		t.Fatalf("missing credential hint: %q", tt.Texts())
	}
	if a.models == nil || a.modelState.ActiveID == "" {
		t.Fatalf("models module not populated: %+v", a.modelState.Profiles)
	}
	// The composer's picker offers the imported profile.
	if !tt.HasText(a.modelState.Profiles[0].Name) {
		t.Fatalf("picker label missing: %q", tt.Texts())
	}
}

func TestSendingOnTheNewSurfaceCreatesAThread(t *testing.T) {
	a := newTestApp(t)
	provider := &chatProvider{replies: []string{"reply from the new runtime"}}
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return provider, llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	a.router.Push("/chat")
	a.sendChat("hello new engine")

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		msgs := a.chat.View.Projection.Peek().Messages
		if len(msgs) >= 2 && !a.chat.View.Projection.Peek().Running && messageText(msgs[1]) == "reply from the new runtime" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	a.reloadConvThreads()
	if len(a.chat.Threads) != 1 {
		t.Fatalf("conversation threads = %d", len(a.chat.Threads))
	}
	if a.chat.View.Thread != a.chat.Threads[0].ID {
		t.Fatalf("open thread = %q, want %q", a.chat.View.Thread, a.chat.Threads[0].ID)
	}
	if got := len(a.chat.View.Projection.Peek().Messages); got < 2 {
		t.Fatalf("messages = %d", got)
	}

	a.router.Push("/chat/" + string(a.chat.Threads[0].ID))
	tt := uitest.New(t, a.View(), 1200, 800)
	for _, want := range []string{"hello new engine", "reply from the new runtime"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	// The sidebar lists the thread under its workspace.
	a.router.Push("/")
	tt = uitest.New(t, a.View(), 1200, 800)
	if !tt.HasText("hello new engine") {
		t.Fatalf("sidebar texts = %q", tt.Texts())
	}
}

func messageText(m core.Message) string {
	out := ""
	for _, p := range m.Parts {
		if p.Kind == core.PartText {
			out += p.Text
		}
	}
	return out
}

func TestModelPickingUpdatesTheActiveProfile(t *testing.T) {
	a := newTestApp(t)
	// Add a second profile with a key so the models module can build it.
	profile := models.Profile{
		ID: string(id.New()), Name: "Second", Family: "openai-chat", BaseURL: "https://example.com/v1",
		Model: "second-model", ContextWindow: 128000, MaxOutput: 4096, Temperature: 0.7,
	}
	if err := a.models.Save(context.Background(), profile); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := a.models.SetAPIKey(context.Background(), profile.ID, "sk-test"); err != nil {
		t.Fatalf("SetAPIKey: %v", err)
	}
	a.reloadModels()
	if len(a.modelState.Profiles) < 2 {
		t.Fatalf("profiles = %d", len(a.modelState.Profiles))
	}
	a.selectModel(profile.ID)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if a.modelState.ActiveID == profile.ID {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.modelState.ActiveID != profile.ID {
		t.Fatalf("active = %q, want %q", a.modelState.ActiveID, profile.ID)
	}
	active, err := a.models.Active(context.Background())
	if err != nil || active.ID != profile.ID {
		t.Fatalf("models.Active = %+v, %v", active, err)
	}
	if _, _, err := a.models.Provider(context.Background(), profile.ID); err != nil {
		t.Fatalf("provider for the picked model: %v", err)
	}
}

func TestUsageSettingsPageUsesNewRecords(t *testing.T) {
	a := newTestApp(t)
	bus.Publish(a.convBus, contract.TurnFinished{
		Thread: "t-usage", Turn: "turn-1", Status: contract.TurnCompleted,
		Usage: contract.TokenUsage{InputTokens: 1500, OutputTokens: 500}, Model: "gpt-x",
		At: time.Now(),
	})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if a.usage.Loaded && len(a.usage.View.Data.Peek().Daily) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	a.router.Push("/settings/usage")
	tt := uitest.New(t, a.View(), 1200, 800)
	for _, want := range []string{"用量", "概览", "Token 用量", "2.0K", "gpt-x"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestMigratedSettingsPages(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/settings/general")
	tt := uitest.New(t, a.View(), 1280, 820)
	for _, want := range []string{"默认工作区", "删除前确认"} {
		if !tt.HasText(want) {
			t.Errorf("general missing %q in %q", want, tt.Texts())
		}
	}
	a.router.Push("/settings/appearance")
	tt.Frame()
	// The appearance page is its setting rows: the theme, contrast and accent
	// controls. It has no preview card.
	for _, want := range []string{"外观", "主题", "对比度", "跟随系统强调色"} {
		if !tt.HasText(want) {
			t.Errorf("appearance missing %q in %q", want, tt.Texts())
		}
	}
	a.router.Push("/settings/about")
	tt.Frame()
	if !tt.HasText("关于") || !tt.HasText("MyGo Native UI") {
		t.Fatalf("about texts = %q", tt.Texts())
	}
	// Providers now comes from the models module.
	a.router.Push("/settings/providers")
	tt.Frame()
	if !tt.HasText("已配置的模型") || !tt.HasText("供应商") || !tt.HasText("添加供应商") {
		t.Fatalf("providers page missing: %q", tt.Texts())
	}
}

func TestModelsPageSwitchesAndProviders(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/settings/providers")
	tt := uitest.New(t, a.View(), 1200, 800)
	for i := 0; i < 3; i++ {
		tt.Frame()
		a.drainPendingChat()
		time.Sleep(5 * time.Millisecond)
	}
	for _, want := range []string{"搜索已配置模型", "已配置的模型", "供应商", "添加供应商"} {
		if !tt.HasText(want) {
			t.Fatalf("models page missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("编辑") || tt.HasText("删除") {
		t.Fatalf("collapsed provider already shows its actions: %q", tt.Texts())
	}

	// The row's switch writes the picker's hidden list.
	if len(a.modelState.Profiles) == 0 {
		t.Fatal("no seeded profile")
	}
	id := a.modelState.Profiles[0].ID
	if err := tt.Click("在输入框中显示 " + a.modelState.Profiles[0].Name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(a.modelState.Hidden, id) {
		t.Fatalf("hidden = %v, want %s", a.modelState.Hidden, id)
	}
	v, err := a.settingsStore.Effective(context.Background(), setting.Workspace{}, preferences.KeyHiddenModels)
	if err != nil {
		t.Fatal(err)
	}
	if list, ok := v.([]string); !ok || !slices.Contains(list, id) {
		t.Fatalf("stored hidden = %v", v)
	}

	// The provider row opens the panel that carries the row actions.
	if err := tt.Click("127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("编辑") || !tt.HasText("删除") {
		t.Fatalf("provider panel missing actions: %q", tt.Texts())
	}

	// A query with no match says so instead of leaving a blank card.
	if err := tt.Focus("搜索已配置模型"); err != nil {
		t.Fatal(err)
	}
	tt.Type("zzz")
	tt.Frame()
	if !tt.HasText("没有匹配的模型。") {
		t.Fatalf("search empty state missing: %q", tt.Texts())
	}
}

func TestAppearancePreferenceDrivesTheTheme(t *testing.T) {
	a := newTestApp(t)
	if err := a.settingsStore.SetUser(context.Background(), preferences.KeyTheme, "dark"); err != nil {
		t.Fatalf("SetUser: %v", err)
	}
	a.reloadAppearance()
	mode, _, follow := a.appearancePrefs()
	if mode != "dark" || !follow {
		t.Fatalf("appearance = %q, %v", mode, follow)
	}
}

func TestMigratedPreferencesDriveConsumers(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()
	if err := a.settingsStore.SetUser(ctx, preferences.KeyWorkspace, "/tmp/preferred"); err != nil {
		t.Fatalf("SetUser workspace: %v", err)
	}
	a.preferencesChanged(preferences.KeyWorkspace)
	if got := a.defaultWorkspace(); got != "/tmp/preferred" {
		t.Fatalf("defaultWorkspace = %q", got)
	}
	if err := a.settingsStore.SetUser(ctx, preferences.KeyShowArchived, true); err != nil {
		t.Fatalf("SetUser archived: %v", err)
	}
	a.preferencesChanged(preferences.KeyShowArchived)
	if !a.showArchived.Peek() {
		t.Fatal("showArchived not applied")
	}
	if err := a.settingsStore.SetUser(ctx, preferences.KeyConfirmDelete, false); err != nil {
		t.Fatalf("SetUser confirm: %v", err)
	}
	if a.prefBool(preferences.KeyConfirmDelete, true) {
		t.Fatal("confirm_delete preference not read")
	}
}

func TestWorkspacePagesAndTrust(t *testing.T) {
	a := newTestApp(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("workspace preview\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.settingsStore.SetUser(context.Background(), preferences.KeyWorkspace, root); err != nil {
		t.Fatalf("SetUser: %v", err)
	}
	a.preferencesChanged(preferences.KeyWorkspace)
	a.ws.Loaded = false
	a.router.Push("/workspace")
	a.ensureWorkspace()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if a.ws.Loaded {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !a.ws.Loaded || a.ws.View.Root.Peek() != root {
		t.Fatalf("workspace not loaded: %+v", a.ws.View)
	}
	tt := uitest.New(t, a.View(), 1200, 800)
	for _, want := range []string{"工作区", "工作区尚未受信任", "hello.txt", "信任并允许运行"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	// Select the file and check the preview.
	a.selectWorkspaceFile("hello.txt")
	for i := 0; i < 100; i++ {
		a.drainPendingChat()
		if strings.Contains(a.ws.View.PreviewText.Peek(), "workspace preview") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	if a.ws.View.Preview.Peek().Path != "hello.txt" || !strings.Contains(a.ws.View.PreviewText.Peek(), "workspace preview") {
		t.Fatalf("preview = %+v, text %q", a.ws.View.Preview, a.ws.View.PreviewText.Peek())
	}
	// Trust the workspace, then run a command.
	a.setWorkspaceTrusted(true)
	for i := 0; i < 100; i++ {
		a.drainPendingChat()
		if a.ws.View.Trusted.Peek() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !a.ws.View.Trusted.Peek() || !a.ws.Workspace.Trusted {
		t.Fatalf("trust not applied: %+v", a.ws.View)
	}
	a.router.Push("/terminal")
	tt.Frame()
	command := "echo workspace-ok"
	if runtime.GOOS == "windows" {
		command = "Write-Output workspace-ok"
	}
	a.runWorkspaceCommand(command)
	for i := 0; i < 200; i++ {
		a.drainPendingChat()
		if !a.ws.View.Running.Peek() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if !strings.Contains(a.ws.View.TerminalText.Peek(), "workspace-ok") {
		t.Fatalf("terminal output = %q", a.ws.View.TerminalText.Peek())
	}
}

func TestAutomationsPageUsesNewModule(t *testing.T) {
	a := newTestApp(t)
	root := t.TempDir()
	job, err := a.autom.Create(context.Background(), automation.Job{
		Title: "Nightly check", Prompt: "Check the repo", Workspace: contract.WorkspaceID(root),
		Mode: contract.ModeAutoEdit, Schedule: automation.ScheduleInterval, IntervalMinutes: 60, Enabled: true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	a.reloadAutomations()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if a.auto.Loaded && len(a.auto.View.Jobs.Peek()) == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	a.router.Push("/automations")
	tt := uitest.New(t, a.View(), 1200, 800)
	for _, want := range []string{"自动化", "Nightly check", "每 1 小时", "已启用", "立即运行"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("Click edit: %v", err)
	}
	tt.Frame()
	if !tt.HasText("编辑自动化") {
		t.Fatalf("form not open: %q", tt.Texts())
	}
	// Saving the edited form updates the job through the module.
	form := a.auto.View.Form.Values()
	form.Title = "Nightly renamed"
	a.saveAutomation(form)
	for i := 0; i < 200; i++ {
		a.drainPendingChat()
		if !a.auto.View.FormOpen.Peek() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	got, err := a.autom.Get(context.Background(), job.ID)
	if err != nil || got.Title != "Nightly renamed" {
		t.Fatalf("job = %+v, %v", got, err)
	}
	a.deleteAutomationJob(job.ID)
	for i := 0; i < 200; i++ {
		a.drainPendingChat()
		if len(a.auto.View.Jobs.Peek()) == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if list, _ := a.autom.List(context.Background()); len(list) != 0 {
		t.Fatalf("jobs after delete = %+v", list)
	}
}

// gatedProvider streams its reply in chunks and waits for the test between
// them, so a frame can be looked at while the answer is still arriving.
type gatedProvider struct {
	chunks []string
	gate   chan struct{}
}

func (p *gatedProvider) Family() llm.Family { return core.FamilyOpenAIChat }

func (p *gatedProvider) Models(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "fake"}}, nil
}

func (p *gatedProvider) Stream(context.Context, llm.Request) (llm.Stream, error) {
	chunks := make([]llm.Chunk, 0, len(p.chunks)+1)
	for _, text := range p.chunks {
		chunks = append(chunks, llm.Chunk{Kind: llm.StreamText, Text: text})
	}
	return &gatedStream{chunks: chunks, gate: p.gate}, nil
}

type gatedStream struct {
	chunks []llm.Chunk
	pos    int
	gate   chan struct{}
}

func (s *gatedStream) Recv() (llm.Chunk, error) {
	if s.pos >= len(s.chunks) {
		return llm.Chunk{}, io.EOF
	}
	if s.pos > 0 {
		<-s.gate
	}
	chunk := s.chunks[s.pos]
	s.pos++
	return chunk, nil
}

func (s *gatedStream) Close() error { return nil }

// TestStreamedReplyRendersOnceAndEnds is the three streaming symptoms seen
// together: the live tail must not repeat text, and once the model finishes
// the turn must leave no running indicator behind without a page switch.
func TestStreamedReplyRendersOnceAndEnds(t *testing.T) {
	a := newTestApp(t)
	gate := make(chan struct{})
	// The turn's goroutine blocks in the provider until the gate opens, and
	// Close waits for it: release it before any failure unwinds the test.
	var openOnce sync.Once
	open := func() { openOnce.Do(func() { close(gate) }) }
	t.Cleanup(open)
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return &gatedProvider{chunks: []string{"part one ", "part two"}, gate: gate},
			llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	a.router.Push("/chat")
	a.sendChat("hi")

	pump := func(cond func() bool) bool {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			a.drainPendingChat()
			if cond() {
				return true
			}
			time.Sleep(2 * time.Millisecond)
		}
		return false
	}

	if !pump(func() bool {
		live := a.chat.View.Live.Peek()
		return live != nil && strings.TrimSpace(live.Text) != ""
	}) {
		t.Fatalf("no live text reached the model: %q / %v", a.chat.Err, a.chat.View.Busy.Peek())
	}
	tt := uitest.New(t, a.View(), 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	if got := strings.Count(strings.Join(tt.Texts(), "\n"), "part one"); got != 1 {
		t.Fatalf("streaming text shown %d times, want 1: %q", got, tt.Texts())
	}

	open()
	if !pump(func() bool {
		snap := a.chat.View.Projection.Peek()
		return !snap.Running && snap.TurnStatus == "completed"
	}) {
		t.Fatalf("turn did not finish: running=%v status=%q", a.chat.View.Projection.Peek().Running, a.chat.View.Projection.Peek().TurnStatus)
	}
	if a.chat.View.Busy.Peek() || a.chat.View.Live.Peek() != nil {
		t.Fatalf("turn finished but the UI is still live: busy=%v live=%+v", a.chat.View.Busy.Peek(), a.chat.View.Live.Peek())
	}
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "part one part two") {
		t.Fatalf("final answer missing: %q", joined)
	}
	if strings.Contains(joined, "工作中") {
		t.Fatalf("a finished turn still shows a running row: %q", joined)
	}
}

// TestChatFramesKeepsTheNewestState covers the coalescer the subscription
// writes into: the frame function reads whatever is newest, so a snapshot that
// ends the turn is never lost behind a later live-only update.
func TestChatFramesKeepsTheNewestState(t *testing.T) {
	var f chatFrames
	gen := f.reset()
	first := session.Projection{Running: true}
	f.put(gen, &first, &session.LiveState{Text: "partial"})
	f.put(gen, nil, &session.LiveState{Text: "more"})
	snap, live := f.take()
	if snap == nil || !snap.Running || live == nil || live.Text != "more" {
		t.Fatalf("take = %+v / %+v", snap, live)
	}
	done := session.Projection{Running: false}
	f.put(gen, &done, nil)
	snap, live = f.take()
	if snap == nil || snap.Running || live != nil {
		t.Fatalf("take after the end = %+v / %+v", snap, live)
	}
	// A session that closed while its reader was in flight must not land on
	// the next one: its generation no longer matches.
	stale := session.Projection{Running: true}
	f.reset()
	f.put(gen, &stale, &session.LiveState{Text: "stale"})
	if snap, live := f.take(); snap != nil || live != nil {
		t.Fatalf("stale generation applied: %+v / %+v", snap, live)
	}
}

// TestHomeKeepsAFailedSendVisible covers the silence a failed first send used to
// produce: the composer cleared, the page said nothing.
func TestHomeKeepsAFailedSendVisible(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/chat")
	a.chat.Err = "database is read-only"
	a.prepareChatHome()
	tt := uitest.New(t, a.View(), 1200, 800)
	if !tt.HasText("database is read-only") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestForkingFromATurnOpensANewThread drives the timeline's fork action: the
// chosen turn moves into a new thread, and the source keeps its own history.
func TestForkingFromATurnOpensANewThread(t *testing.T) {
	a := newTestApp(t)
	provider := &chatProvider{replies: []string{"first answer", "second answer"}}
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return provider, llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	a.router.Push("/chat")

	a.sendChat("first question")
	waitIdle(t, a, 2)
	a.sendChat("second question")
	waitIdle(t, a, 4)

	srcID := a.chat.View.Thread
	msgs := a.chat.View.Projection.Peek().Messages
	if len(msgs) != 4 {
		t.Fatalf("messages before the fork = %d", len(msgs))
	}
	second := msgs[2].ID

	a.forkFromTurn(second)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if a.chat.View.Thread != srcID && len(a.chat.View.Projection.Peek().Messages) == 4 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.chat.View.Thread == srcID {
		t.Fatalf("the fork did not open a thread (err=%q threads=%d)", a.chat.Err, len(a.chat.Threads))
	}
	forked := a.chat.View.Projection.Peek().Messages
	if got := len(forked); got != 4 {
		t.Fatalf("fork messages = %d", got)
	}
	for i, want := range []string{"first question", "first answer", "second question", "second answer"} {
		if got := messageText(forked[i]); got != want {
			t.Fatalf("fork message %d = %q, want %q", i, got, want)
		}
	}
	src, err := a.conv.Session(context.Background(), srcID)
	if err != nil {
		t.Fatalf("source session: %v", err)
	}
	if got := len(src.Snapshot().Messages); got != 4 {
		t.Fatalf("source messages = %d, want its own history", got)
	}
	if len(a.chat.Threads) != 2 {
		t.Fatalf("threads = %d", len(a.chat.Threads))
	}
}

// waitIdle drains posted work until the transcript holds want messages and the
// turn has settled.
func waitIdle(t *testing.T, a *App, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		p := a.chat.View.Projection.Peek()
		if len(p.Messages) >= want && !p.Running {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("transcript did not settle at %d messages: %+v", want, a.chat.View.Projection.Peek())
}
