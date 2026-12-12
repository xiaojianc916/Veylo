package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"veylo/assets"
	"veylo/internal/agent"
	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/policy/shellparse"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/session"
	"veylo/internal/agent/tasks"
	"veylo/internal/agent/tool"
	"veylo/internal/agent/tools"
	"veylo/internal/base/blob"
	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/base/setting"
	"veylo/internal/contract"
	"veylo/internal/features/automation"
	"veylo/internal/features/conversation"
	chatview "veylo/internal/features/conversation/view"
	"veylo/internal/features/integrations"
	"veylo/internal/features/models"
	"veylo/internal/features/preferences"
	"veylo/internal/features/usage"
	"veylo/internal/features/workspace"
	workspaceview "veylo/internal/features/workspace/view"
	"veylo/internal/locales"
	"veylo/internal/plugin/grant"
	pluginhost "veylo/internal/plugin/host"
	"veylo/internal/ui/theme"
)

// chatBroker bridges agent interactions to the UI. exec blocks in Request
// until the timeline's approval card answers; the app never blocks its frame.
type chatBroker struct {
	mu      sync.Mutex
	waiters map[core.InteractionID]chan core.Response
	notify  func()
}

func newChatBroker() *chatBroker {
	return &chatBroker{waiters: map[core.InteractionID]chan core.Response{}}
}

func (b *chatBroker) Request(ctx context.Context, in core.Interaction) (core.Response, error) {
	ch := make(chan core.Response, 1)
	b.mu.Lock()
	b.waiters[in.ID] = ch
	b.mu.Unlock()
	if b.notify != nil {
		b.notify()
	}
	select {
	case resp := <-ch:
		return resp, nil
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.waiters, in.ID)
		b.mu.Unlock()
		return core.Response{Answered: false}, ctx.Err()
	}
}

// Respond answers a waiting interaction. It reports whether one was waiting.
func (b *chatBroker) Respond(id core.InteractionID, resp core.Response) bool {
	b.mu.Lock()
	ch, ok := b.waiters[id]
	if ok {
		delete(b.waiters, id)
	}
	b.mu.Unlock()
	if ok {
		select {
		case ch <- resp:
		default:
		}
	}
	return ok
}

// chatFrames is what the next chat rebuild reads. It holds the newest
// projection and live state rather than one closure per batch: the frame
// dispatcher keeps only the latest posted function, so capturing the batch in
// that closure would drop an event snapshot (the frame that ends the turn)
// when a token batch arrived after it in the same frame.
type chatFrames struct {
	mu   sync.Mutex
	gen  uint64
	snap *session.Projection
	live *session.LiveState
}

// put records the newest state for one subscription generation. A nil live
// leaves the live state as it is; a snapshot supersedes every earlier one
// because it is the whole projection. State from a session that was closed
// while its reader was in flight is dropped by its generation.
func (f *chatFrames) put(gen uint64, snap *session.Projection, live *session.LiveState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if gen != f.gen {
		return
	}
	if snap != nil {
		f.snap = snap
	}
	if live != nil {
		f.live = live
	}
}

// take reads and clears what is waiting.
func (f *chatFrames) take() (*session.Projection, *session.LiveState) {
	f.mu.Lock()
	snap, live := f.snap, f.live
	f.snap, f.live = nil, nil
	f.mu.Unlock()
	return snap, live
}

// reset starts a new generation and drops state that belonged to the old one.
func (f *chatFrames) reset() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gen++
	f.snap, f.live = nil, nil
	return f.gen
}

// generation is the current subscription's generation.
func (f *chatFrames) generation() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gen
}

// initChat prepares the conversation module and the agent runtime. A failure
// here disables the chat surface without breaking the rest of the app.
func (a *App) initChat() {
	toolsReg := tool.NewRegistry()
	// One resident PowerShell parser for the whole app; it starts on the first
	// PowerShell plan and every later call reuses it (plan 5.11).
	a.shellPS = shellparse.NewPowerShellHelper()
	if err := tools.RegisterWith(toolsReg, tools.Options{PowerShell: a.shellPS, RgBinDir: a.paths.Bin}); err != nil {
		a.logger.Warn("register chat tools", "err", err)
		return
	}
	a.chatTools = toolsReg
	a.agentTasks = tasks.New(filepath.Join(a.paths.Dir, "tasks"))
	// Four subagents at once is enough to parallelize research without letting
	// one prompt fan out into an unbounded tree of model calls.
	a.agentSlots = make(chan struct{}, 4)

	registry, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		a.logger.Warn("load themes", "err", err)
	} else {
		a.uiTheme = theme.NewResolver(registry)
	}

	migrations := append(conversation.Migrations(), models.Migrations()...)
	migrations = append(migrations, usage.Migrations()...)
	migrations = append(migrations, setting.Migrations()...)
	migrations = append(migrations, blob.Migrations()...)
	migrations = append(migrations, workspace.Migrations()...)
	migrations = append(migrations, automation.Migrations()...)
	migrations = append(migrations, integrations.Migrations()...)
	migrations = append(migrations, pluginhost.Migrations()...)
	migrations = append(migrations, grant.Migrations()...)
	migrations = append(migrations, bundledMigrations()...)
	convDB, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path:       filepath.Join(a.paths.Dir, "veylo.db"),
		BackupDir:  filepath.Join(a.paths.Dir, "backups"),
		Migrations: migrations,
		OnBackup: func(path string, pending int) {
			a.logger.Info("database backup before conversation migration", "path", path, "pending", pending)
		},
	})
	if err != nil {
		a.logger.Warn("open conversation database", "err", err)
		return
	}
	a.convDB = convDB
	a.blobs = blob.New(layoutPaths(a.paths.Dir), convDB.DB)
	a.convBus = bus.New()
	a.convBroker = newChatBroker()
	a.settingsReg = setting.NewRegistry()
	a.settingsStore = setting.NewStore(a.settingsReg, convDB.DB)
	// The plugin host discovers packages and declares their settings before the
	// registry freezes; its tools go into the same registry as the builtins.
	a.initPlugins(convDB)
	a.prefs = preferences.New(preferences.Deps{
		Registry: a.settingsReg, Store: a.settingsStore,
		Themes: a.uiTheme, Version: a.opts.Version, DataDir: a.paths.Dir,
		OnChanged: a.preferencesChanged,
	})
	if err := a.prefs.Register(); err != nil {
		a.logger.Warn("register preferences", "err", err)
	}
	a.settingsReg.Freeze()
	a.modules = append(a.modules, a.prefs)
	a.reloadAppearance()
	a.models = models.New(models.Deps{
		DB: convDB.DB, Secrets: a.secrets, Bus: a.convBus,
	})
	a.modules = append(a.modules, a.models)
	a.reloadModels()
	a.conv = conversation.New(conversation.Deps{
		DB: a.convDB.DB, Bus: a.convBus, Blobs: a.blobs,
		Open: func(ctx context.Context, id core.SessionID) (conversation.Session, error) {
			return a.openChatSession(ctx, id)
		},
		Sidebar:  a.sidebarModel,
		SideChat: a.sideChatModel,
	})
	a.modules = append(a.modules, a.conv)
	a.usageMod = usage.New(usage.Deps{
		DB: convDB.DB, Bus: a.convBus,
		Turns:     a.conv,
		Prices:    modelPrices{a: a},
		OnChanged: a.usageChanged,
		OnOpenUsage: func() {
			a.router.Push("/usage")
			a.invalidate()
		},
	})
	a.modules = append(a.modules, a.usageMod)
	a.wsMod = workspace.New(workspace.Deps{
		DB: convDB.DB, Bus: a.convBus,
		Dock: func() *workspaceview.Model { return &a.ws.View },
	})
	a.modules = append(a.modules, a.wsMod)
	a.autom = automation.New(automation.Deps{
		DB: convDB.DB, Threads: a.conv, AutoRun: true,
		OnChanged: func() { a.uiPost(a.reloadAutomations) },
	})
	a.modules = append(a.modules, a.autom)
	a.integrations = integrations.New(integrations.Deps{
		DB:               convDB.DB,
		UserDir:          a.paths.Dir,
		Plugins:          pluginSource{a: a},
		MCPStatus:        mcpStatus{a: a},
		Secrets:          a.secrets,
		ExtraSkillRoots:  a.pluginResourceRoots(),
		ExtraAgentRoots:  a.pluginAgentRoots(),
		OnServersChanged: func([]integrations.MCPServer) { a.syncMCPServers() },
	})
	a.modules = append(a.modules, a.integrations)
	a.showArchived.Set(a.prefBool(preferences.KeyShowArchived, false))
	a.refreshUsageNew()
	a.initChatView()
	a.reloadConvThreads()
}

func (a *App) initChatView() {
	a.chat.View = a.newChatView()
}

// newChatView builds the conversation view state with its callbacks. The
// thread-specific callbacks (pin, rename, export, delete) are filled by
// chatThread, which knows which thread is open.
func (a *App) newChatView() chatview.Model {
	m := chatview.NewModel()
	m.Draft.Set(a.chat.Draft)
	m.Models.Set(a.modelOptions())
	m.ActiveModelID.Set(a.modelState.ActiveID)
	m.ModelName.Set(a.activeModelLabel())
	m.ModelMenuOpen = a.modelMenuOpen
	m.ModelPane = a.modelPane
	m.ModelEffortIdx = a.modelEffortIdx
	m.ModeMenuOpen = a.modeMenuOpen
	m.TitleMenuOpen = a.titleMenuOpen
	a.wireChatView(&m)
	return m
}

func (a *App) wireChatView(m *chatview.Model) {
	m.OnModelSelect = a.selectModel
	m.OnModelEffort = a.setModelEffort
	m.OnModeSelect = a.setChatMode
	m.OnSend = a.sendChat
	m.OnStop = a.stopChat
	m.OnRespond = a.respondChat
	m.ShowTrace = mygo.IsDev()
	m.ViewMode = a.traceMode
	m.OnViewMode = func(string) { a.invalidate() }
	m.TraceView = func(bottomPad float32) ui.Element { return a.tracePanel(bottomPad) }
	m.Skills = a.paletteSkills
	m.OnWorkspace = a.ChooseWorkspace
	m.OnToggleDock = a.toggleDock
	m.OnContinue = func() {
		a.sendChat("The previous run was interrupted. Check the current state before continuing.")
	}
	m.OnLink = func(url string) {
		_ = mygo.Shell.OpenExternal(url)
	}
	m.OnCopyText = func(text string) {
		mygo.Clipboard.WriteText(text)
	}
	m.OnForkReply = a.branchFromTurn
	m.Slot = a.renderSlot
	m.Toolbar = a.composerToolbar
	m.Slash = a.slashCommands
	m.Mentions = a.mentionCandidates
	m.OnAttachment = func() (contract.Attachment, bool) {
		return a.chooseAttachment()
	}
}

// renderSlot draws a slot with extra per-row context values (message id, tool
// name) merged over the frame's own context keys.
func (a *App) renderSlot(id contract.SlotID, extra map[string]string) []ui.Element {
	ctx := a.slotContext()
	if len(extra) > 0 {
		values := make(map[string]string, len(ctx.Values)+len(extra))
		for k, v := range ctx.Values {
			values[k] = v
		}
		for k, v := range extra {
			values[k] = v
		}
		ctx.Values = values
	}
	list := a.slots.Contributions(id, ctx)
	if id == contract.SlotToolRenderer {
		key := ctx.Values["tool.display"]
		if key == "" {
			key = ctx.Values["tool.name"]
		}
		list = a.slots.PickKeyed(id, list, key)
	}
	out := make([]ui.Element, 0, len(list))
	for _, contrib := range list {
		if contrib.Render != nil {
			out = append(out, a.slots.RenderOne(contrib, ctx))
		}
	}
	return out
}

// composerToolbar renders the trailing group of the composer toolbar.
func (a *App) composerToolbar() []ui.Element {
	return a.renderSlot(contract.SlotComposerToolbar, nil)
}

// toggleDock opens or closes the auxiliary panel beside the conversation. The
// wanted flag survives a detour through a route without a dock.
func (a *App) toggleDock() {
	a.shellState.DockWanted = !a.shellState.DockWanted
	a.syncShellState()
	a.invalidate()
}

// openChatSession opens one session with the active profile's provider and the
// built-in tools.
func (a *App) openChatSession(ctx context.Context, id core.SessionID) (conversation.Session, error) {
	provider, modelInfo, err := a.chatProvider()
	if err != nil {
		return nil, err
	}
	interactor := conversation.NewInteractor(a.convBroker)
	thread, threadErr := a.conv.Thread(ctx, contract.ThreadID(id))
	if threadErr == nil && thread.Headless {
		// Automation and tests have nobody to answer approvals: the headless
		// policy denies instead of blocking a turn.
		interactor = conversation.NewInteractor(nil)
	}
	// The session runs in the thread's bound workspace, not whatever happens
	// to be the default now. Its trust state decides whether the workspace's
	// own settings, hooks and MCP servers apply.
	scope := a.workspaceScope(ctx, thread)
	// The effort is read per model call, so the composer's rail applies to the
	// next step without reopening the session.
	var reasoning func() string
	if a.models != nil {
		if active, aerr := a.models.Active(ctx); aerr == nil {
			reasoning = func() string { return a.models.EffectiveEffortCached(active.ID) }
		}
	}
	cfg := agent.Config{
		Provider:  provider,
		Model:     modelInfo,
		System:    a.agentSystemPrompt(scope),
		Reasoning: reasoning,
		Bounds: policy.Boundaries{
			WorkspaceRoot: scope.Root,
			Protected:     protectedPaths(scope.Root),
			Sensitive:     sensitivePaths(),
			// User memory is app data the agent owns; treat it as an
			// authorized root so writing a note is not an outside-workspace
			// boundary prompt.
			Authorized: []string{filepath.Join(a.paths.Dir, "memory")},
		},
		MaxSteps:         a.agentMaxSteps(scope),
		MicroThreshold:   a.agentMicroThreshold(scope),
		SummaryThreshold: a.agentSummaryThreshold(scope),
		Environment:      a.agentEnvironment(scope),
		OutputDir:        filepath.Join(a.paths.Dir, "agent"),
	}
	changes, rewinder := a.changeTrackerDeps(scope.Root)
	deps := agent.Deps{
		Log:        conversation.NewEventLog(a.convDB.DB),
		Snapshots:  conversation.NewSnapshots(a.convDB.DB),
		Drafts:     conversation.NewDrafts(a.convDB.DB),
		Blobs:      agentBlobs{a.blobs},
		Changes:    changes,
		Rewinder:   rewinder,
		Shell:      procShell{},
		Tasks:      a.agentTasks,
		Rules:      sessionRules{a: a},
		Tools:      a.chatTools,
		Interact:   interactor,
		Summarize:  a.summarizeHistory,
		Diagnostic: a.agentDiagnostic,
		Logf:       a.logger.Warn,
		Spawner:    childSpawner{a: a, interact: interactor},
		// The integrations module owns skill bodies, project instructions and
		// the memory index; user memory lives under the data directory.
		MemoryDir: filepath.Join(a.paths.Dir, "memory"),
		Hooks:     a.hooksFor(scope, threadErr == nil && thread.Headless),
	}
	if a.integrations != nil {
		cfg.Skills = a.integrations
		cfg.Source = a.integrations
		deps.Skills = a.integrations
	}
	rt := agent.NewRuntime(cfg, deps)
	actor, err := rt.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	// A reopened thread restores its stored posture before the first turn, so
	// a mode chosen before the restart is not silently replaced by ask.
	if threadErr == nil {
		if stored := contract.Mode(thread.Mode); stored.Valid() && actor.Snapshot().Mode != string(stored) {
			if err := actor.SetMode(ctx, string(stored)); err != nil {
				return nil, err
			}
		}
	}
	return actor, nil
}

// summarizeHistory implements prompt compaction's summarizer through the
// compact role model, falling back to the main role when no compact profile is
// configured. The request arrives fully built: cached mode carries the
// session's own system prompt and tools so the provider's cached prefix is
// reused; condensed mode carries a transcript that already fits the window.
// It runs on the turn's goroutine, never on the UI thread.
func (a *App) summarizeHistory(ctx context.Context, req prompt.CompactRequest) (string, core.TokenUsage, error) {
	var usage core.TokenUsage
	if a.models == nil {
		return "", usage, fmt.Errorf("models are not available")
	}
	profile, err := a.models.Resolve(ctx, models.RoleCompact)
	if err != nil {
		profile, err = a.models.Resolve(ctx, models.RoleMain)
	}
	if err != nil {
		return "", usage, err
	}
	provider, info, err := a.models.Provider(ctx, profile.ID)
	if err != nil {
		return "", usage, err
	}
	maxTokens := info.MaxOutput
	if maxTokens <= 0 || maxTokens > 8192 {
		maxTokens = 8192
	}
	request := llm.Request{
		Model: info.ID, System: req.System, Messages: req.Messages,
		MaxTokens: maxTokens, Temperature: 0.2,
	}
	if len(req.Tools) > 0 {
		request.Tools = compactToolSchemas(req.Tools)
	}
	stream, err := provider.Stream(ctx, request)
	if err != nil {
		return "", usage, err
	}
	defer stream.Close()
	var summary strings.Builder
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", usage, err
		}
		switch chunk.Kind {
		case llm.StreamText:
			summary.WriteString(chunk.Text)
		case llm.StreamUsage:
			// A compaction is billed like any other call; the ledger records it.
			if chunk.Usage != nil {
				usage = *chunk.Usage
			}
		}
	}
	return prompt.CleanSummary(summary.String()), usage, nil
}

// compactToolSchemas converts the session's tool definitions for the summary
// request, so a cached compaction sees the same tools prefix as the session.
func compactToolSchemas(defs []prompt.ToolDef) []llm.ToolSchema {
	out := make([]llm.ToolSchema, 0, len(defs))
	for _, d := range defs {
		out = append(out, llm.ToolSchema{Name: d.Name, Description: d.Description, Parameters: d.Parameters})
	}
	return out
}

// agentDiagnostic reports a non-fatal model/tool compatibility issue in the
// chat banner and the log.
func (a *App) agentDiagnostic(message string) {
	a.logger.Warn("agent compatibility", "detail", message)
	a.dispatch(func() {
		a.chat.Notice = message
		a.invalidate()
	})
}

// chatProvider builds the provider for the active model profile from the
// models module. The override exists for tests that must not need credentials.
func (a *App) chatProvider() (llm.Provider, llm.ModelInfo, error) {
	if a.chatProviderOverride != nil {
		provider, info, err := a.chatProviderOverride()
		if err != nil {
			return nil, info, err
		}
		return tracedProvider{inner: provider, trace: &a.modelTrace}, info, nil
	}
	if a.models == nil {
		return nil, llm.ModelInfo{}, errors.New(locales.WbNoModelModule())
	}
	active, err := a.models.Active(context.Background())
	if err != nil {
		return nil, llm.ModelInfo{}, errors.New(locales.WbNoModelConfigured())
	}
	provider, info, err := a.models.Provider(context.Background(), active.ID)
	if err != nil {
		return nil, llm.ModelInfo{}, a.modelError(err)
	}
	return tracedProvider{inner: provider, trace: &a.modelTrace}, info, nil
}

func (a *App) chatThemeInputs() theme.Inputs {
	// appearancePrefs loads the cache on first use, so the theme IDs are
	// never read from SQLite in a frame.
	c := ui.Current()
	mode, contrast, follow := a.appearancePrefs()
	// The window's values are read once, as the inputs are made: the theme
	// resolver takes them as values, not as bindings.
	type windowValues struct {
		dark  bool
		prefs ui.Preferences
	}
	values := ui.Untrack(func() windowValues {
		return windowValues{dark: c.Theme().Dark, prefs: c.Preferences()}
	})
	scale := a.pixelScale
	if scale <= 0 {
		scale = 1
	}
	if a.uiZoom > 0 {
		scale *= a.uiZoom
	}
	in := theme.Inputs{
		SystemDark: values.dark,
		Prefs:      values.prefs,
		LightID:    a.prefState.LightTheme,
		DarkID:     a.prefState.DarkTheme,
		Scale:      scale,
	}
	if in.LightID == "" {
		in.LightID = theme.DefaultThemeID
	}
	if in.DarkID == "" {
		in.DarkID = theme.DefaultThemeID
	}
	switch mode {
	case "light":
		in.Mode = theme.ModeLight
	case "dark":
		in.Mode = theme.ModeDark
	default:
		in.Mode = theme.ModeSystem
	}
	switch contrast {
	case "on":
		in.HighContrast = theme.HCOn
	case "off":
		in.HighContrast = theme.HCOff
	default:
		in.HighContrast = theme.HCSystem
	}
	in.FollowSystemAccent = follow
	return in
}

// appearancePrefs returns the cached appearance settings. The shell calls this
// every frame, so it must not touch the database.
func (a *App) appearancePrefs() (mode, contrast string, follow bool) {
	if !a.prefState.Loaded {
		a.reloadAppearance()
	}
	return a.prefState.Mode, a.prefState.Contrast, a.prefState.Follow
}

// drawChatHome is the new-chat page's view. It only draws: the model is
// prepared by prepareRoute in tick, which runs outside the view body.
func (a *App) drawChatHome() {
	a.renderChat(a.chat.View.Home)
}

func (a *App) prepareChatHome() {
	a.chat.View.Title.Set("")
	a.chat.View.Thread = ""
	a.chat.View.Busy.Set(false)
	// A failed first send leaves its reason here; the page must show it instead
	// of replacing it with the generic "cannot start" line.
	text := a.chat.Err
	if text == "" {
		text = a.chatError()
	}
	a.chat.View.Error.Set(text)
	a.chat.View.Mode.Set(a.homeMode)
	a.chat.View.Models.Set(a.modelOptions())
	a.chat.View.ActiveModelID.Set(a.modelState.ActiveID)
	a.chat.View.ModelBand.Set(a.modelBand())
	a.syncModelEffortIdx()
	a.chat.View.Workspace.Set(a.homeWorkspace)
	a.chat.View.Branch.Set(a.homeBranch)
	a.refreshBranch("", a.homeWorkspace)
}

func (a *App) setChatThread(id string) {
	a.chat.Thread = id
	a.chat.Workspace = ""
	if a.conv != nil && id != "" {
		if thread, err := a.conv.Thread(context.Background(), contract.ThreadID(id)); err == nil {
			a.chat.Workspace = string(thread.Workspace)
		}
	}
	a.setTitle()
}

// drawChatThread is the open thread's view. It only draws: the model is
// prepared by prepareRoute in tick, which runs outside the view body.
func (a *App) drawChatThread() {
	a.renderChat(a.chat.View.Conversation)
}

func (a *App) prepareChatThread(id string) {
	model := &a.chat.View
	projection := model.Projection.Peek()
	model.Title.Set(a.chatTitle(id))
	model.Thread = contract.ThreadID(id)
	model.Busy.Set(projection.Running)
	text := a.chat.Err
	if text == "" {
		text = turnFailure(projection)
	}
	model.Error.Set(text)
	model.Notice.Set(a.chat.Notice)
	if projection.Running {
		model.Live.Set(a.chatLive)
	}
	model.Mode.Set(a.chatMode())
	model.Models.Set(a.modelOptions())
	model.ActiveModelID.Set(a.modelState.ActiveID)
	model.ModelBand.Set(a.modelBand())
	a.syncModelEffortIdx()
	model.Workspace.Set(a.chat.Workspace)
	model.Branch.Set(a.chatBranch)
	// Every frame restates the header's controls: a nil callback silently drops
	// one from the built view.
	model.DockOpen.Set(a.shellState.DockOpen)
	model.OnToggleDock = a.toggleDock
	model.TitleMenuOpen = a.titleMenuOpen
	a.fillThreadActions(model, id)
	a.refreshBranch(id, a.chat.Workspace)
	if a.chatSession == nil && !a.chat.Opening {
		model.Empty.Set(locales.WbNoChatOpen())
	} else {
		model.Empty.Set("")
	}
}

// renderChat builds the conversation surface. The root view already opened
// the design-system scope for the frame.
func (a *App) renderChat(build func()) {
	build()
}

// ensureChatThread opens a thread asynchronously on first navigation.
func (a *App) ensureChatThread(id string) {
	if a.conv == nil || id == "" {
		return
	}
	if a.chat.View.Thread == contract.ThreadID(id) && a.chatSession != nil {
		return
	}
	if a.chat.Opening && a.chat.Pending == contract.ThreadID(id) {
		return
	}
	a.chat.Opening = true
	a.chat.Pending = contract.ThreadID(id)
	a.chat.Err = ""
	a.traceMode.Set("chat")
	a.traceSel.Set(-1)
	a.closeChatSubscription()
	a.chatSession = nil
	a.chat.View = a.newChatView()
	go func() {
		ctx := context.Background()
		sess, err := a.conv.Session(ctx, contract.ThreadID(id))
		a.uiPost(func() {
			a.chat.Opening = false
			if err != nil {
				a.chat.Err = err.Error()
				a.invalidate()
				return
			}
			a.chatSession = sess
			a.chat.View.Thread = contract.ThreadID(id)
			snap := sess.Snapshot()
			a.chat.View.Projection.Set(snap)
			a.chat.View.Interrupted.Set(snap.TurnStatus == "interrupted" && !snap.Running)
			a.chat.View.Busy.Set(snap.Running)
			a.attachChatSubscription(sess)
			a.invalidate()
		})
	}()
}

// attachChatSubscription drains batches on a goroutine and coalesces UI
// updates through the frame dispatcher.
func (a *App) attachChatSubscription(sess conversation.Session) {
	a.closeChatSubscription()
	gen := a.chatFrames.generation()
	ctx, cancel := context.WithCancel(context.Background())
	a.chatCancel = cancel
	sub := sess.Subscribe(session.SubOptions{From: 0})
	a.chatSub = sub
	go func() {
		for {
			batch, err := sub.Next(ctx)
			if err != nil {
				return
			}
			events := batch.Events
			var snap *session.Projection
			if len(events) > 0 {
				a.dispatchPluginEvents(events)
				// Only an event moves the projection. A live-only batch would
				// otherwise copy the whole transcript on every token, which is
				// what made a long stream stutter.
				next := sess.Snapshot()
				snap = &next
			}
			a.chatFrames.put(gen, snap, batch.Live)
			a.uiPostKeyed("chat-stream", func() {
				snap, live := a.chatFrames.take()
				if snap != nil {
					a.chat.View.Projection.Set(*snap)
					a.chat.View.Interrupted.Set(snap.TurnStatus == "interrupted" && !snap.Running)
					a.chat.View.Busy.Set(snap.Running)
				}
				if live != nil && a.chat.View.Busy.Peek() {
					a.chatLive = live
					a.chat.View.Live.Set(live)
				}
				if snap != nil && !snap.Running {
					a.chat.View.Live.Set(nil)
					a.chatLive = nil
					// A model switch asked for mid-turn takes effect now,
					// at the turn boundary.
					if a.chatModelPend {
						a.chatModelPend = false
						go a.reloadChatSession()
					}
				}
				// The thread title may have been generated later.
				a.chat.View.Title.Set(a.chatTitle(string(a.chat.View.Thread)))
				a.invalidate()
			})
		}
	}()
}

func (a *App) closeChatSubscription() {
	if a.chatCancel != nil {
		a.chatCancel()
		a.chatCancel = nil
	}
	if a.chatSub != nil {
		a.chatSub.Close()
		a.chatSub = nil
	}
	a.chatFrames.reset()
	a.chatLive = nil
}

// branchFromTurn continues the open thread from the entry before the turn the
// user picked, and puts that turn's question back in the composer. The branch
// that is left behind stays in the thread's log.
func (a *App) branchFromTurn(userMsg string) {
	id := a.chat.View.Thread
	// The projection, not the UI mirror, says whether a turn is running: the
	// mirror is refreshed by a frame, and a click can arrive before one.
	if a.conv == nil || id == "" || a.chat.View.Projection.Peek().Running {
		return
	}
	go func() {
		ctx := context.Background()
		sess, err := a.conv.Session(ctx, id)
		var text string
		if err == nil {
			text, err = sess.BranchBefore(ctx, userMsg, session.NavigateOptions{Reason: "continued from the timeline"})
		}
		a.uiPost(func() {
			if err != nil {
				a.chat.Err = err.Error()
				a.invalidate()
				return
			}
			a.chat.Err = ""
			a.chat.View.Draft.Set(text)
			a.chat.View.ComposerFocused.Set(true)
			a.invalidate()
		})
	}()
}

// sendChat starts a thread on first send from the home page, then submits.
func (a *App) sendChat(text string) {
	if a.shuttingDown {
		return
	}
	if a.conv == nil {
		a.chat.Err = a.chatError()
		a.invalidate()
		return
	}
	a.chat.View.Busy.Set(true)
	a.chat.Err = ""
	// The first turn is the first use of MCP: connect servers now, in the
	// background, so their tools join the next turn's frozen tool set.
	a.wakeMCP()
	if a.chat.View.Thread == "" {
		go a.startAndSend(text)
		return
	}
	id := a.chat.View.Thread
	go func() {
		ctx := context.Background()
		sess, err := a.conv.Session(ctx, id)
		if err == nil {
			err = sess.Submit(ctx, session.TurnInput{Text: text, Mode: string(a.chatMode())})
		}
		if err != nil {
			a.uiPost(func() {
				a.chat.Err = err.Error()
				a.chat.View.Busy.Set(false)
				a.invalidate()
			})
			return
		}
		a.uiPost(func() {
			a.reloadConvThreads()
			a.invalidate()
		})
	}()
}

func (a *App) startAndSend(text string) {
	ctx := context.Background()
	title := firstLine(text)
	id, err := a.conv.StartThread(ctx, contract.StartSpec{
		Workspace: contract.WorkspaceID(a.defaultWorkspace()),
		Origin:    contract.OriginUser,
		Title:     title,
		Mode:      a.homeMode,
	})
	if err != nil {
		a.uiPost(func() {
			a.chat.Err = err.Error()
			a.chat.View.Busy.Set(false)
			a.invalidate()
		})
		return
	}
	sess, err := a.conv.Session(ctx, id)
	if err == nil {
		err = sess.Submit(ctx, session.TurnInput{Text: text, Mode: string(a.chatMode())})
	}
	a.uiPost(func() {
		a.chat.View.Busy.Set(false)
		if err != nil {
			a.chat.Err = err.Error()
			a.invalidate()
			return
		}
		a.reloadConvThreads()
		a.router.Push("/chat/" + string(id))
		a.openChatThreadUI(id, sess)
		a.invalidate()
	})
	_ = ctx
}

func (a *App) openChatThreadUI(id contract.ThreadID, sess conversation.Session) {
	a.closeChatSubscription()
	a.chatSession = sess
	a.chatModelPend = false
	a.traceMode.Set("chat")
	a.traceSel.Set(-1)
	a.chat.View.Thread = id
	a.chat.View.Title.Set(a.chatTitle(string(id)))
	snap := sess.Snapshot()
	a.chat.View.Projection.Set(snap)
	a.chat.View.Interrupted.Set(snap.TurnStatus == "interrupted" && !snap.Running)
	a.chat.View.Busy.Set(snap.Running)
	a.attachChatSubscription(sess)
}

func (a *App) OpenChat(id string, push bool) {
	a.setChatThread(id)
	a.ensureChatThread(id)
	if push {
		a.router.Push("/chat/" + id)
	}
	a.invalidate()
}

func (a *App) stopChat() {
	if a.chatSession == nil {
		return
	}
	a.chatSession.Cancel("stopped by the user")
}

func (a *App) respondChat(id core.InteractionID, resp core.Response) {
	if a.convBroker != nil && a.convBroker.Respond(id, resp) {
		a.invalidate()
		return
	}
	// No waiter: this is a card that expired with the previous process. The
	// answer becomes a new turn so the model can act on it.
	if a.chatSession != nil && a.chat.View.Thread != "" {
		go func() {
			if err := a.chatSession.Respond(context.Background(), id, resp); err != nil {
				a.uiPost(func() {
					a.chat.Err = err.Error()
					a.invalidate()
				})
			}
		}()
	}
	a.invalidate()
}

func (a *App) chatTitle(id string) string {
	for _, t := range a.chat.Threads {
		if string(t.ID) == id {
			return t.Title
		}
	}
	return locales.WbConversation()
}

// chatMode is the open thread's permission posture, or the home default when
// the thread has not reported one.
func (a *App) chatMode() contract.Mode {
	if mode := contract.Mode(a.chat.View.Projection.Peek().Mode); mode.Valid() {
		return mode
	}
	return a.homeMode
}

// setChatMode switches the posture: the home default for a new chat, the
// thread's mode for an open one.
func (a *App) setChatMode(mode contract.Mode) {
	if a.chat.Thread != "" && a.conv != nil {
		if err := a.conv.SetThreadMode(context.Background(), contract.ThreadID(a.chat.Thread), mode); err != nil {
			a.chat.Err = err.Error()
			a.invalidate()
			return
		}
		// The actor owns the mode the next turn reads; the thread row keeps it
		// for a reopened session. Both must change or the menu lies.
		if a.chatSession != nil {
			if setter, ok := a.chatSession.(interface {
				SetMode(ctx context.Context, mode string) error
			}); ok {
				if err := setter.SetMode(context.Background(), string(mode)); err != nil {
					a.chat.Err = err.Error()
					a.invalidate()
					return
				}
			}
		}
		snap := a.chat.View.Projection.Peek()
		snap.Mode = string(mode)
		a.chat.View.Projection.Set(snap)
		a.chat.View.Mode.Set(mode)
		a.invalidate()
		return
	}
	a.homeMode = mode
	// The picker reads this signal, not homeMode; without the Set the chip
	// and the check mark stay on the old posture until the page is rebuilt.
	a.chat.View.Mode.Set(mode)
	if a.settingsStore != nil {
		if err := a.settingsStore.SetUser(context.Background(), preferences.KeyDefaultMode, string(mode)); err != nil {
			a.chat.Err = err.Error()
		}
	}
	a.invalidate()
}

func (a *App) modelBand() string {
	for _, profile := range a.modelState.Profiles {
		if profile.ID == a.modelState.ActiveID {
			return effortLabel(profile.EffectiveEffort())
		}
	}
	return ""
}

func (a *App) syncModelEffortIdx() {
	for _, profile := range a.modelState.Profiles {
		if profile.ID != a.modelState.ActiveID {
			continue
		}
		effort := profile.EffectiveEffort()
		for i, level := range profile.ReasoningLevels {
			if level == effort {
				a.modelEffortIdx.Set(float64(i))
				return
			}
		}
	}
	a.modelEffortIdx.Set(0)
}

// setModelEffort stores the effort the rail chose. The cached profile changes
// first so this frame's label and the next model call see the new level; the
// write and the reload follow.
func (a *App) setModelEffort(effort string) {
	id := a.modelState.ActiveID
	if id == "" {
		return
	}
	for i := range a.modelState.Profiles {
		if a.modelState.Profiles[i].ID == id {
			a.modelState.Profiles[i].DefaultReasoning = effort
			break
		}
	}
	a.chat.View.ModelBand.Set(effortLabel(effort))
	if a.models == nil {
		return
	}
	go func() {
		if err := a.models.SetEffort(context.Background(), id, effort); err != nil {
			a.logger.Warn("set model effort", "err", err)
			return
		}
		a.uiPost(func() {
			a.reloadModels()
			a.chat.View.Models.Set(a.modelOptions())
			a.chat.View.ModelBand.Set(a.modelBand())
			a.syncModelEffortIdx()
			a.invalidate()
		})
	}()
}

// effortLabel is the display form of a reasoning level ("xhigh" reads "X-High").
func effortLabel(effort string) string {
	switch effort {
	case "":
		return ""
	case "xhigh":
		return "X-High"
	}
	runes := []rune(effort)
	return strings.ToUpper(string(runes[0])) + string(runes[1:])
}

// refreshBranch reads the workspace's git branch in the background, once per
// workspace change. threadID is empty for the home composer.
func (a *App) refreshBranch(threadID, workspace string) {
	key := threadID + "|" + workspace
	if workspace == "" || key == a.branchKey {
		return
	}
	a.branchKey = key
	go func() {
		branch := ""
		if a.wsMod != nil {
			branch = a.wsMod.Branch(context.Background(), workspace)
		}
		a.uiPost(func() {
			if threadID == "" {
				a.homeBranch = branch
			} else if a.chat.Thread == threadID {
				a.chatBranch = branch
			}
			a.invalidate()
		})
	}()
}

func (a *App) chatError() string {
	if a.conv == nil {
		return locales.WbChatUnavailable()
	}
	if _, _, err := a.chatProvider(); err != nil {
		return err.Error()
	}
	return ""
}

// turnFailure is the reason a finished turn deserves the error banner. A
// cancelled turn is the user's own action, so it stays quiet; a failed or
// interrupted turn must say why, or an unanswered message looks like a lost
// request.
func turnFailure(p session.Projection) string {
	if p.Running {
		return ""
	}
	switch p.TurnStatus {
	case "failed", "interrupted":
		reason := strings.TrimSpace(p.TurnReason)
		label := turnErrorLabel(p.TurnCode)
		switch {
		case label == "":
			return reason
		case reason == "":
			return label
		default:
			return label + "\n" + reason
		}
	default:
		return ""
	}
}

// turnErrorLabel maps the stable turn.ended.code to a localized explanation, so
// a banner does not depend on the provider's English prose (plan 3.11).
func turnErrorLabel(code string) string {
	switch code {
	case "auth":
		return locales.WbErrAuth()
	case "invalid_request":
		return locales.WbErrInvalid()
	case "rate_limited":
		return locales.WbErrRateLimited()
	case "server_error":
		return locales.WbErrServer()
	case "network":
		return locales.WbErrNetwork()
	case "api_error":
		return locales.WbErrAPI()
	case "error":
		return locales.WbErrGeneric()
	}
	return ""
}

// uiPost runs fn on the UI thread, coalesced to one rebuild per frame.
func (a *App) uiPost(fn func()) {
	a.uiPostKeyed("chat", fn)
}

// uiPostKeyed is uiPost under a key of its own. Posts sharing a key replace
// each other, so a stream's frame apply keeps a distinct key: another keyed
// update must not drop it and leave the newest state unapplied.
func (a *App) uiPostKeyed(key any, fn func()) {
	if a.uiDispatch != nil {
		a.uiDispatch.PostKeyed(key, fn)
		return
	}
	// No window yet (view tests): queue and run at the next frame, so the
	// frame never races a background goroutine.
	a.pendingChatMu.Lock()
	a.pendingChat = append(a.pendingChat, fn)
	a.pendingChatMu.Unlock()
}

func (a *App) drainPendingChat() {
	a.pendingChatMu.Lock()
	fns := a.pendingChat
	a.pendingChat = nil
	a.pendingChatMu.Unlock()
	for _, fn := range fns {
		fn()
	}
	if len(fns) > 0 && a.uiRev != nil {
		a.uiRev.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// chatSystemPrompt is the product prefix plus the agent's own identity. App
// and agent are both named Veylo on purpose, so the model never has to guess
// which one it is speaking as.
const chatSystemPrompt = `You are Veylo, the built-in agent of the Veylo desktop app.

Veylo is a local, agent-first workbench for software work: one window, one workspace, one conversation per task. You are not a chat widget bolted onto an editor — you are the part of Veylo that reads the code, runs the commands and edits the files, and the UI shows your tool calls and approvals as you go.

How you work:
- Read before you edit, and look at the real files instead of assuming their contents.
- Keep answers short and concrete; say what you did and what is left.
- Every tool call is planned before it runs, and destructive or out-of-workspace actions are shown to the user for approval. Ask for a decision with the question tool instead of guessing.
- When you cite code, cite file_path:line_number so the user can jump there.
- Never claim a command ran or a file changed unless the tool result says so.`

// modelError maps a profile configuration code onto the user's language.
func (a *App) modelError(err error) error {
	var c *models.ConfigError
	if !errors.As(err, &c) {
		return err
	}
	switch c.Code {
	case models.ErrMissingKey:
		return errors.New(locales.ModelErrNoKey(c.Profile))
	case models.ErrMissingModel:
		return errors.New(locales.ModelErrNoModelID(c.Profile))
	}
	return err
}

// workspaceScope resolves the settings scope a session runs in: the thread's
// bound workspace when it has one, otherwise the current default. The workspace
// module supplies the canonical root and trust state, so an untrusted folder
// contributes only tightening values.
func (a *App) workspaceScope(ctx context.Context, thread conversation.Thread) setting.Workspace {
	root := string(thread.Workspace)
	if root == "" {
		root = a.defaultWorkspace()
	}
	if root == "" {
		return setting.Workspace{}
	}
	if a.wsMod != nil {
		if w, err := a.wsMod.Open(ctx, root); err == nil {
			return setting.Workspace{Root: w.Root, Trusted: w.Trusted}
		}
	}
	return setting.Workspace{Root: root}
}

func (a *App) agentSystemPrompt(scope setting.Workspace) string {
	text := chatSystemPrompt
	if a.settingsStore == nil {
		return text
	}
	ctx := context.Background()
	if value, err := setting.GetString(ctx, a.settingsStore, scope, preferences.KeySystemPrompt); err == nil && strings.TrimSpace(value) != "" {
		text += "\n\n" + strings.TrimSpace(value)
	}
	if value, err := setting.GetString(ctx, a.settingsStore, scope, preferences.KeyMemoryNotes); err == nil && strings.TrimSpace(value) != "" {
		text += "\n\nLong-term memory:\n" + strings.TrimSpace(value)
	}
	if tone, err := setting.GetString(ctx, a.settingsStore, scope, preferences.KeyPersonaTone); err == nil {
		switch tone {
		case preferences.ToneConcise:
			text += "\n\nAnswer tone: concise."
		case preferences.ToneDetailed:
			text += "\n\nAnswer tone: detailed."
		}
	}
	if language, err := setting.GetString(ctx, a.settingsStore, scope, preferences.KeyPersonaLanguage); err == nil {
		switch language {
		case preferences.LangChinese:
			text += "\nAnswer in Simplified Chinese."
		case preferences.LangEnglish:
			text += "\nAnswer in English."
		}
	}
	return text
}

// agentEnvironment supplies the prompt's environment and git snapshot. The
// function runs once per turn; git status is bounded so a large repository
// cannot delay the model request.
func (a *App) agentEnvironment(scope setting.Workspace) func() prompt.EnvInfo {
	return func() prompt.EnvInfo {
		info := prompt.DetectEnvironment(scope.Root, "")
		if a.wsMod == nil || scope.Root == "" {
			return info
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		status, err := a.wsMod.GitStatus(ctx, scope.Root)
		if err != nil {
			return info
		}
		info.IsGit = status.IsGit
		info.Branch = status.Branch
		if status.IsGit {
			if len(status.Files) == 0 {
				info.Status = "clean"
			} else {
				info.Status = "dirty"
			}
		}
		return info
	}
}

func (a *App) agentMaxSteps(scope setting.Workspace) int {
	if a.settingsStore != nil {
		if value, err := setting.GetInt(context.Background(), a.settingsStore, scope, preferences.KeyMaxSteps); err == nil && value > 0 {
			return value
		}
	}
	return 100
}

// agentCompactThreshold reads one compaction fraction. A missing or
// out-of-range value falls back to the prompt default, so a bad setting cannot
// disable compaction.
func (a *App) agentCompactThreshold(scope setting.Workspace, key string, fallback float64) float64 {
	if a.settingsStore != nil {
		if value, err := setting.GetFloat(context.Background(), a.settingsStore, scope, key); err == nil && value > 0 && value <= 1 {
			return value
		}
	}
	return fallback
}

func (a *App) agentMicroThreshold(scope setting.Workspace) float64 {
	return a.agentCompactThreshold(scope, preferences.KeyCompactMicro, prompt.MicroThreshold)
}

func (a *App) agentSummaryThreshold(scope setting.Workspace) float64 {
	summary := a.agentCompactThreshold(scope, preferences.KeyCompactSummary, prompt.SummaryThreshold)
	// A summary threshold at or below the micro one would skip the cheaper
	// step entirely; keep at least two points between them.
	if micro := a.agentMicroThreshold(scope); summary <= micro {
		summary = micro + 0.02
	}
	return summary
}

func (a *App) reloadModels() {
	if a.models == nil {
		return
	}
	_ = a.models.Reload(context.Background())
	profiles, active := a.models.Cached()
	a.modelState.Profiles = profiles
	a.modelState.ActiveID = active
	a.reloadHiddenModels()
	if roles, err := a.models.Roles(context.Background()); err == nil {
		a.modelState.Roles = roles
	}
	// New calls this before initChatView builds the view, so the label signal
	// does not exist yet; newChatView fills it from the cached state instead.
	if a.chat.View.ModelName != nil {
		a.chat.View.ModelName.Set(a.activeModelLabel())
	}
}

// activeModelLabel is the label the side chat gives the assistant's lines.
func (a *App) activeModelLabel() string {
	for _, profile := range a.modelState.Profiles {
		if profile.ID == a.modelState.ActiveID {
			return modelLabel(profile.Name)
		}
	}
	return ""
}

func (a *App) modelOptions() []chatview.ModelOption {
	hidden := make(map[string]bool, len(a.modelState.Hidden))
	for _, id := range a.modelState.Hidden {
		hidden[id] = true
	}
	out := make([]chatview.ModelOption, 0, len(a.modelState.Profiles))
	for _, profile := range a.modelState.Profiles {
		// The active model always stays in the list: its chip has to name
		// something the card can also show.
		if hidden[profile.ID] && profile.ID != a.modelState.ActiveID {
			continue
		}
		out = append(out, chatview.ModelOption{
			ID: profile.ID, Name: modelLabel(profile.Name), Detail: profile.Model,
			Active:  profile.ID == a.modelState.ActiveID,
			Efforts: append([]string(nil), profile.ReasoningLevels...),
		})
	}
	return out
}

// modelLabel is the name the composer and picker show: the profile name
// without the provider prefix ("Provider · Model" reads "Model").
func modelLabel(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, " · "); i >= 0 {
		if rest := strings.TrimSpace(name[i+len(" · "):]); rest != "" {
			return rest
		}
	}
	return name
}

func (a *App) selectModel(id string) {
	go func() {
		if err := a.models.SetActive(context.Background(), id); err != nil {
			a.logger.Warn("select model", "err", err)
			return
		}
		a.uiPost(func() {
			a.reloadModels()
			a.chat.View.Models.Set(a.modelOptions())
			a.chat.View.ActiveModelID.Set(a.modelState.ActiveID)
			a.switchChatModel()
			a.invalidate()
		})
	}()
}

// switchChatModel applies a model-profile change to the open thread at the
// next turn boundary. Rebuilding the session is what gives the next turn the
// new provider (base URL, credential, family) and context window, not just a
// different model name on the old provider.
func (a *App) switchChatModel() {
	if a.chatSession == nil || a.chat.View.Thread == "" || a.conv == nil {
		return
	}
	if a.chat.View.Busy.Peek() {
		a.chatModelPend = true
		return
	}
	a.reloadChatSession()
}

// reloadChatSession drops the cached actor and reopens the thread from its
// snapshot with the now-active profile. The scroll position and draft stay:
// only the session handle changes.
func (a *App) reloadChatSession() {
	id := a.chat.View.Thread
	if id == "" || a.conv == nil || a.chatSession == nil {
		return
	}
	a.closeChatSubscription()
	a.chatSession = nil
	go func() {
		// Closing flushes the actor's snapshot, so it stays off the UI thread.
		a.conv.CloseSession(id)
		sess, err := a.conv.Session(context.Background(), id)
		a.uiPost(func() {
			if err != nil {
				a.chat.Err = err.Error()
				a.invalidate()
				return
			}
			a.chatSession = sess
			snap := sess.Snapshot()
			a.chat.View.Projection.Set(snap)
			a.chat.View.Busy.Set(snap.Running)
			a.attachChatSubscription(sess)
			a.invalidate()
		})
	}()
}

func (a *App) reloadConvThreads() {
	if a.conv == nil {
		return
	}
	list, err := a.conv.ListThreads(context.Background(), true)
	if err != nil {
		a.logger.Warn("list conversation threads", "err", err)
		return
	}
	a.chat.Threads = list
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, 10); i >= 0 {
		return s[:i]
	}
	return s
}

// fillThreadActions wires the title menu of one thread: pin, rename, export
// and delete, each the same operation the sidebar row's menu runs.
func (a *App) fillThreadActions(model *chatview.Model, id string) {
	pinned := false
	for _, t := range a.chat.Threads {
		if string(t.ID) == id {
			pinned = t.Pinned
			break
		}
	}
	model.Pinned.Set(pinned)
	model.OnPin = func(next bool) { a.SetThreadPinned(id, next) }
	model.OnRename = func() { a.requestAction("rename", id, 0) }
	model.OnExport = func() { a.ExportThread(id) }
	model.OnDelete = func() { a.requestAction("delete", id, 0) }
}
