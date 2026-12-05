// Package app holds Poietica's application state, wires the agent, store and
// plugin runtime together, and builds the Native UI shell.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"github.com/egoist/mygo/ui/markdown"

	"poietica/internal/agent"
	"poietica/internal/agent/llm"
	"poietica/internal/agent/session"
	"poietica/internal/agent/tool"
	"poietica/internal/base/bus"
	"poietica/internal/base/db"
	"poietica/internal/base/logx"
	"poietica/internal/base/secret"
	"poietica/internal/base/setting"
	"poietica/internal/contract"
	"poietica/internal/domain"
	"poietica/internal/features/automation"
	automationview "poietica/internal/features/automation/view"
	"poietica/internal/features/conversation"
	chatview "poietica/internal/features/conversation/view"
	"poietica/internal/features/integrations"
	integrationsview "poietica/internal/features/integrations/view"
	"poietica/internal/features/models"
	"poietica/internal/features/preferences"
	"poietica/internal/features/usage"
	usageview "poietica/internal/features/usage/view"
	"poietica/internal/features/workspace"
	workspaceview "poietica/internal/features/workspace/view"
	"poietica/internal/platform"
	"poietica/internal/plugins"
	"poietica/internal/store"
	"poietica/internal/tools"
	"poietica/internal/ui/theme"
	"poietica/internal/workbench/dispatch"
	"poietica/internal/workbuddy"
)

// Options configures a new App.
type Options struct {
	DataDir string
	Version string
	Logger  *slog.Logger
	// Redactor is shared with the credential store, which registers every
	// value it serves so logs and events can strip it.
	Redactor *logx.Redactor
	// Keychain overrides the credential backend. Tests pass a memory backend so
	// they never read or write the real OS keychain.
	Keychain secret.Backend
}

// navItem is one selectable row of the sidebar.
type navItem struct {
	id    string // route or "header:<name>"
	kind  string // header, thread, panel
	title string
	sub   string
	icon  string
	// thread data for thread rows
	thread domain.Thread
}

// rowAction is a sidebar thread menu choice applied after the list is built.
type rowAction struct {
	kind string
	id   string
	seq  int64
}

// App is the whole application state.
type App struct {
	opts   Options
	paths  platform.Paths
	logger *slog.Logger

	store   *store.Store
	secrets *secret.Store
	engine  *agent.Engine

	// New architecture: conversation module, its runtime and the chat surface.
	conv        *conversation.Module
	convDB      *db.Handle
	convBus     *bus.Bus
	convBroker  *chatBroker
	convThreads []conversation.Thread
	chatTools   *tool.Registry
	uiTheme     *theme.Resolver
	uiDispatch  *dispatch.Dispatcher
	chatView    chatview.Model
	chatSession conversation.Session
	chatSub     *session.Subscription
	chatCancel  context.CancelFunc
	chatLive    *session.LiveState
	chatDraft   string
	chatErr     string
	chatOpening bool
	chatPending contract.ThreadID

	// Model profiles owned by features/models.
	models        *models.Module
	modelProfiles []models.Profile
	modelActiveID string
	modelMenuOpen bool

	// Preferences feature.
	settingsReg   *setting.Registry
	settingsStore *setting.Store
	prefs         *preferences.Module

	// Automation feature.
	autom       *automation.Module
	autoView    automationview.Model
	autoLoaded  bool
	autoLoading bool

	// Workspace feature.
	wsMod          *workspace.Module
	wsView         workspaceview.Model
	wsWorkspace    workspace.Workspace
	wsPreviewText  string
	wsTerminalText string
	wsCommand      string
	wsRunning      bool
	wsLoaded       bool
	wsLoading      bool

	// Integrations feature.
	integrations *integrations.Module
	intView      integrationsview.Model
	intLoaded    map[string]bool
	intLoading   map[string]bool

	// Usage feature.
	usageMod        *usage.Module
	usageData       usageview.PageData
	usageToday      contract.TokenUsage
	usageNewLoaded  bool
	usageNewLoading bool

	// pendingChat holds UI updates posted before a window exists (view tests).
	pendingChatMu sync.Mutex
	pendingChat   []func()
	// chatProviderOverride lets tests supply a provider without credentials.
	chatProviderOverride func() (llm.Provider, llm.ModelInfo, error)
	registry             *tools.Registry
	plugins              *plugins.Manager
	workbuddy            *workbuddy.Service

	router *ui.Router
	win    *mygo.Window

	threads       []domain.Thread
	profiles      []domain.Profile
	activeProfile domain.Profile

	thread   domain.Thread
	threadID string
	messages []domain.Message
	chatList ui.ListState
	draft    string
	drafts   map[string]string

	md                markdown.Options
	expandedTools     map[string]bool
	expandedReasoning map[string]bool

	sidebarList     ui.ListState
	sidebarItems    []navItem
	sidebarSelected int
	sidebarRoute    string
	search          string
	showArchived    bool
	pendingAction   *rowAction

	sidebarOpen      bool
	searchOpen       bool
	expandedGroups   map[string]bool
	lastTurnDuration time.Duration
	threadBranch     string
	homeBranch       string
	postureOpen      bool
	modelOpen        bool
	// modelPane is the page the model popover shows: "band" (the effort rail)
	// or "list" (the model choices), as Poietica's two-pane selector.
	modelPane string

	homeWorkspace string
	homeDraft     string
	homeMode      domain.ThreadMode
	homeApproval  domain.ApprovalMode
	homeGoal      string
	homeEffort    string

	renameOpen bool
	renameID   string
	renameText string

	deleteOpen bool
	deleteID   string

	profileForm        domain.Profile
	profileFormID      string
	profileDeleteOpen  bool
	profileDeleteID    string
	profileName        string
	profileBaseURL     string
	profileModel       string
	profileAPIKey      string
	profileKind        int
	profileMaxTokens   float64
	profileTemperature float64
	profileError       string

	agentLoaded        bool
	agentMaxSteps      float64
	agentMaxTokens     float64
	agentToolTimeout   float64
	agentContextBudget float64
	agentSystemPrompt  string
	systemPromptDirty  bool

	steerNext bool

	planID       string
	planDetails  bool
	planRevising bool
	planFeedback string

	questionID    string
	questionPage  int
	questionPicks map[string]map[string]bool
	questionOther map[string]*string
	questionNote  string
	questionSkip  map[string]bool

	pluginInputs  map[string]string
	pluginMessage string
	pluginError   string

	wbLogin         *wbLoginView
	wbLoginOpen     bool
	wbError         string
	wbBusy          string
	wbRemoveID      string
	wbRemoveOpen    bool
	memoryNotes     string
	memoryNotesLoad bool

	usage       domain.UsageSummary
	usageLoaded bool

	grants       []domain.Approval
	grantsLoaded bool

	automations         []domain.Automation
	automationLoaded    bool
	automationFormOpen  bool
	automationEditing   string
	automationTitle     string
	automationPrompt    string
	automationWorkspace string
	automationSchedule  int
	automationInterval  float64
	automationDaily     string
	automationApproval  domain.ApprovalMode
	automationMessage   string
	automationError     string
	automationRunning   map[string]bool
	automationMu        sync.Mutex

	reviewWorkspace string
	reviewFiles     []reviewFile
	reviewSelected  int
	reviewDiff      string
	reviewDiffTitle string
	reviewLoading   bool
	reviewLoaded    bool
	reviewError     string

	terminalOut     string
	terminalCmd     string
	terminalRunning bool
	terminalFocus   bool

	dock dockState

	commands []command.Item
	palette  command.State

	syncScheduled atomic.Bool
	closing       context.CancelFunc
}

// New opens the store, seeds plugins and wires the runtime.
func New(opts Options) (*App, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	paths := platform.PathsFor(opts.DataDir)
	if err := platform.EnsureDirs(paths.Dir); err != nil {
		return nil, err
	}
	st, err := store.Open(paths.Database)
	if err != nil {
		return nil, err
	}
	layout := layoutPaths(opts.DataDir)
	secrets, secErr := secret.Open(secret.Options{
		Dir:      layout.Secrets,
		Redactor: opts.Redactor,
		Keychain: opts.Keychain,
	})
	if secErr != nil {
		st.Close()
		return nil, secErr
	}
	a := &App{
		opts:               opts,
		paths:              paths,
		logger:             opts.Logger,
		store:              st,
		secrets:            secrets,
		registry:           tools.BuiltinRegistry(),
		router:             ui.NewRouter("/"),
		drafts:             map[string]string{},
		expandedTools:      map[string]bool{},
		expandedReasoning:  map[string]bool{},
		pluginInputs:       map[string]string{},
		questionPicks:      map[string]map[string]bool{},
		questionOther:      map[string]*string{},
		questionSkip:       map[string]bool{},
		automationRunning:  map[string]bool{},
		intLoaded:          map[string]bool{},
		intLoading:         map[string]bool{},
		expandedGroups:     map[string]bool{},
		automationDaily:    "09:00",
		automationInterval: 60,
		automationApproval: domain.ApprovalBuild,
		sidebarOpen:        true,
		homeMode:           domain.ModeChat,
		homeApproval:       domain.ApprovalBuild,
		md:                 markdown.Options{},
		dock:               newDockState(),
	}
	// The sidebar list writes its choice through this pointer. It must stay
	// stable: reassigning it every frame resets the user's click before
	// Changed can be read.
	a.sidebarSelected = -1
	a.sidebarList.Selected = &a.sidebarSelected
	a.md.OnLink = func(url string) {
		if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "mailto:") {
			_ = mygo.Shell.OpenExternal(url)
		}
	}
	a.palette = command.State{Label: "Commands"}

	if err := a.seedSettings(); err != nil {
		st.Close()
		return nil, err
	}
	a.ReloadProfiles()
	a.homeWorkspace, _ = st.GetSetting("default_workspace")
	if v, ok := st.GetSetting("default_approval"); ok && domain.ApprovalMode(v).Valid() {
		a.homeApproval = domain.ApprovalMode(v)
	}
	if len(a.profiles) == 0 {
		if _, err := st.EnsureDefaultProfile(); err == nil {
			a.ReloadProfiles()
		}
	} else if p, err := st.ActiveProfile(); err == nil {
		a.activeProfile = p
	}

	a.initChat()
	if err := plugins.SeedBundled(paths.Plugins, opts.Version); err != nil {
		opts.Logger.Warn("seed bundled plugins", "err", err)
	}
	a.plugins = plugins.New(paths.Plugins, st, a.registry, a)
	a.workbuddy = workbuddy.New(workbuddy.Deps{
		Store:  st,
		Logger: opts.Logger,
		EmitChanged: func() {
			a.dispatch(func() {
				a.ReloadProfiles()
				a.invalidate()
			})
		},
		EmitLogin:      a.workbuddyLoginEvent,
		RegisterModels: a.registerWorkBuddyModels,
		RemoveModels:   a.removeWorkBuddyModels,
	})
	a.syncProfileSecrets()
	a.engine = agent.New(st, a.registry)
	a.engine.SetSecretResolver(a.secretForProfile)
	a.engine.SetArtifactsDir(filepath.Join(paths.Dir, "artifacts"))
	a.engine.SetHooks(a)
	a.engine.Subscribe(a.onEngineEvent)
	a.plugins.LoadAll()
	a.ReloadThreads()
	if a.homeWorkspace != "" {
		a.refreshBranch("", a.homeWorkspace)
	}
	return a, nil
}

func (a *App) seedSettings() error {
	defaults := map[string]string{
		"default_workspace":        "",
		"default_approval":         string(domain.ApprovalBuild),
		agent.SettingMaxSteps:      "0",
		agent.SettingMaxTokens:     "0",
		agent.SettingToolTimeout:   "120",
		agent.SettingContextBudget: "96000",
		agent.SettingSystemExtra:   "",
		"ui.show_archived":         "false",
		"appearance.theme":         "system",
	}
	for k, v := range defaults {
		if _, ok := a.store.GetSetting(k); !ok {
			if err := a.store.SetSetting(k, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// ApplyTheme hands the saved appearance to MyGo. Call it before App.Run;
// package tests that never run the app must not call it, because MyGo's
// theme module needs a running main loop.
func (a *App) ApplyTheme() { a.applyTheme() }

// Store returns the app's store.
func (a *App) Store() *store.Store { return a.store }

// Engine returns the agent engine.
func (a *App) Engine() *agent.Engine { return a.engine }

// Plugins returns the plugin manager.
func (a *App) Plugins() *plugins.Manager { return a.plugins }

// Paths returns the app's data paths.
func (a *App) Paths() platform.Paths { return a.paths }

// AttachWindow binds the app to its window and sets the first title.
func (a *App) AttachWindow(win *mygo.Window) {
	a.win = win
	a.uiDispatch = dispatch.New(dispatch.Options{
		Main:       func(fn func()) { mygo.RunOnMain(fn) },
		Invalidate: win.Invalidate,
	})
	a.setTitle()
}

// StartBackground starts the plugin file watcher.
func (a *App) StartBackground(ctx context.Context) {
	var cancel context.CancelFunc
	ctx, cancel = context.WithCancel(ctx)
	a.closing = cancel
	go a.plugins.StartWatcher(ctx, 2*time.Second)
	go a.automationLoop(ctx)
	go a.engine.ConnectMCP(ctx)
	a.workbuddy.Start()
}

// Close stops runs, the watcher and the store.
func (a *App) Close() {
	if a.closing != nil {
		a.closing()
	}
	a.workbuddy.Stop()
	a.engine.StopAll()
	a.closeChatSubscription()
	if a.autom != nil {
		_ = a.autom.Stop(context.Background())
	}
	if a.prefs != nil {
		_ = a.prefs.Stop(context.Background())
	}
	if a.usageMod != nil {
		_ = a.usageMod.Stop(context.Background())
	}
	if a.models != nil {
		_ = a.models.Stop(context.Background())
	}
	if a.conv != nil {
		_ = a.conv.Stop(context.Background())
	}
	if a.convBus != nil {
		a.convBus.Close()
	}
	if a.convDB != nil {
		_ = a.convDB.Close()
	}
	if a.uiDispatch != nil {
		a.uiDispatch.Stop()
	}
	_ = a.store.Close()
}

// View returns the window content.
func (a *App) View() func(c *ui.Context) { return a.view }

// --- data loading -----------------------------------------------------------

// ReloadThreads refreshes the sidebar's thread list.
func (a *App) ReloadThreads() {
	list, err := a.store.ListThreads(domain.ThreadFilter{IncludeArchived: true})
	if err != nil {
		a.logger.Warn("list threads", "err", err)
		return
	}
	a.threads = list
}

// ReloadProfiles refreshes provider profiles and the active one.
func (a *App) ReloadProfiles() {
	profiles, err := a.store.ListProfiles()
	if err != nil {
		a.logger.Warn("list profiles", "err", err)
		return
	}
	for i := range profiles {
		profiles[i] = a.hydrateProfile(profiles[i])
	}
	a.profiles = profiles
	if p, err := a.store.ActiveProfile(); err == nil {
		a.activeProfile = a.hydrateProfile(p)
	}
}

// ReloadThread reloads the open thread and its messages.
func (a *App) ReloadThread() {
	if a.threadID == "" {
		return
	}
	t, err := a.store.GetThread(a.threadID)
	if err != nil {
		if err == store.ErrNotFound {
			a.thread = domain.Thread{}
			a.threadID = ""
			a.messages = nil
			a.router.Replace("/")
		}
		return
	}
	msgs, err := a.store.ListMessages(a.threadID)
	if err != nil {
		a.logger.Warn("load messages", "err", err)
		return
	}
	a.thread = t
	a.messages = msgs
	a.lastTurnDuration = 0
	if runs, runErr := a.store.ListRuns(a.threadID, 1); runErr == nil && len(runs) > 0 &&
		!runs[0].StartedAt.IsZero() && !runs[0].EndedAt.IsZero() {
		a.lastTurnDuration = runs[0].EndedAt.Sub(runs[0].StartedAt)
	}
	a.setTitle()
}

// OpenThread switches to a thread and its route.
func (a *App) OpenThread(id string, push bool) {
	if a.threadID == id {
		return
	}
	if a.threadID != "" {
		a.drafts[a.threadID] = a.draft
	}
	t, err := a.store.GetThread(id)
	if err != nil {
		return
	}
	a.threadID = id
	a.thread = t
	a.messages, _ = a.store.ListMessages(id)
	a.draft = a.drafts[id]
	a.chatList = ui.ListState{}
	a.terminalCmd = ""
	a.threadBranch = ""
	a.refreshBranch(id, t.Workspace)
	if push {
		a.router.Push("/threads/" + id)
	}
	a.setTitle()
}

// NewThread creates and opens a thread.
func (a *App) NewThread(workspace string, mode domain.ThreadMode, approval domain.ApprovalMode, goal, effort string) (domain.Thread, error) {
	if !mode.Valid() {
		mode = domain.ModeChat
	}
	if !approval.Valid() {
		approval = domain.ApprovalBuild
	}
	t, err := a.store.CreateThread(domain.Thread{
		Title:        "New thread",
		Workspace:    workspace,
		ProfileID:    a.activeProfile.ID,
		ApprovalMode: approval,
		Mode:         mode,
		Effort:       effort,
		Goal:         goal,
	})
	if err != nil {
		return domain.Thread{}, err
	}
	a.ReloadThreads()
	a.OpenThread(t.ID, true)
	a.plugins.Emit("thread.created", map[string]any{
		"threadID": t.ID, "title": t.Title, "workspace": t.Workspace,
	})
	return t, nil
}

func (a *App) refreshBranch(threadID, workspace string) {
	if strings.TrimSpace(workspace) == "" {
		return
	}
	go func() {
		branch := gitBranch(workspace)
		a.dispatch(func() {
			if threadID == "" {
				a.homeBranch = branch
				return
			}
			if a.threadID == threadID {
				a.threadBranch = branch
			}
		})
	}()
}

func (a *App) setTitle() {
	if a.win == nil {
		return
	}
	title := "Poietica"
	if a.thread.ID != "" {
		title = a.thread.Title + " — Poietica"
	}
	a.win.SetTitle(title)
}

// updateThread applies fn to the open thread and persists it.
func (a *App) updateThread(fn func(*domain.Thread)) {
	if a.threadID == "" {
		return
	}
	a.updateThreadByID(a.threadID, fn)
}

// updateThreadByID applies fn to any thread, including a dock-local side
// thread that is not the one open in the main pane.
func (a *App) updateThreadByID(id string, fn func(*domain.Thread)) {
	if id == "" {
		return
	}
	t, err := a.store.GetThread(id)
	if err != nil {
		a.logger.Warn("load thread", "id", id, "err", err)
		return
	}
	fn(&t)
	if err := a.store.UpdateThread(t); err != nil {
		a.logger.Warn("update thread", "err", err)
		return
	}
	if a.threadID == t.ID {
		a.thread = t
		a.setTitle()
	}
	for i := range a.threads {
		if a.threads[i].ID == t.ID {
			a.threads[i] = t
		}
	}
}

// --- actions ----------------------------------------------------------------

// SendFromComposer sends the open thread's draft.
func (a *App) SendFromComposer() {
	text := strings.TrimSpace(a.draft)
	if text == "" || a.threadID == "" {
		return
	}
	_, _, err := a.engine.Send(a.threadID, text)
	if err != nil {
		a.logger.Warn("send", "err", err)
		return
	}
	a.draft = ""
	a.drafts[a.threadID] = ""
	a.ReloadThread()
	a.ReloadThreads()
	a.plugins.Emit("message.user", map[string]any{
		"threadID": a.threadID, "threadTitle": a.thread.Title, "text": text,
	})
	a.invalidate()
}

// SendHome creates a thread from the home composer and sends its first
// message.
func (a *App) SendHome() {
	text := strings.TrimSpace(a.homeDraft)
	if text == "" || strings.TrimSpace(a.homeWorkspace) == "" {
		return
	}
	t, err := a.NewThread(a.homeWorkspace, a.homeMode, a.homeApproval, strings.TrimSpace(a.homeGoal),
		a.homeEffortFor(a.activeProfile))
	if err != nil {
		a.logger.Warn("create thread", "err", err)
		return
	}
	a.homeDraft = ""
	if _, _, err := a.engine.Send(t.ID, text); err != nil {
		a.logger.Warn("send", "err", err)
		return
	}
	a.ReloadThread()
	a.ReloadThreads()
	a.plugins.Emit("message.user", map[string]any{
		"threadID": t.ID, "threadTitle": t.Title, "text": text,
	})
	a.invalidate()
}

// StopRun cancels the open thread's run.
func (a *App) StopRun() {
	a.engine.Stop(a.threadID)
	a.ReloadThread()
	a.invalidate()
}

// RetryRun reruns the last user message.
func (a *App) RetryRun() {
	if err := a.engine.Retry(a.threadID); err != nil {
		a.logger.Warn("retry", "err", err)
		return
	}
	a.ReloadThread()
	a.invalidate()
}

// Approve resolves the pending permission request.
func (a *App) Approve(id string, approved bool) {
	if err := a.engine.ResolveApproval(id, approved, ""); err != nil {
		a.logger.Warn("approval", "err", err)
	}
	a.ReloadThread()
	a.invalidate()
}

// ForkThread copies the thread (up to seq, 0 for all) and opens the copy.
func (a *App) ForkThread(id string, seq int64) {
	t, err := a.store.ForkThread(id, seq, "")
	if err != nil {
		a.logger.Warn("fork", "err", err)
		return
	}
	a.ReloadThreads()
	a.OpenThread(t.ID, true)
}

// SetThreadPinned toggles a thread's pin.
func (a *App) SetThreadPinned(id string, pinned bool) {
	_ = a.store.SetThreadPinned(id, pinned)
	if a.threadID == id {
		a.thread.Pinned = pinned
	}
	a.ReloadThreads()
}

// SetThreadArchived toggles a thread's archive flag.
func (a *App) SetThreadArchived(id string, archived bool) {
	_ = a.store.SetThreadArchived(id, archived)
	if a.threadID == id {
		a.thread.Archived = archived
	}
	a.ReloadThreads()
	a.invalidate()
}

// DeleteThread removes a thread and leaves its page.
func (a *App) DeleteThread(id string) {
	_ = a.store.DeleteThread(id)
	if a.threadID == id {
		a.threadID = ""
		a.thread = domain.Thread{}
		a.messages = nil
		a.router.Replace("/")
	}
	a.ReloadThreads()
	a.invalidate()
}

// RenameThread opens the rename dialog.
func (a *App) RenameThread(id, current string) {
	a.renameID = id
	a.renameText = current
	a.renameOpen = true
}

func (a *App) applyRename() {
	name := strings.TrimSpace(a.renameText)
	if name == "" || a.renameID == "" {
		a.renameOpen = false
		return
	}
	t, err := a.store.GetThread(a.renameID)
	if err != nil {
		a.renameOpen = false
		return
	}
	t.Title = name
	_ = a.store.UpdateThread(t)
	if a.threadID == t.ID {
		a.thread.Title = name
		a.setTitle()
	}
	a.renameOpen = false
	a.ReloadThreads()
}

// ChooseWorkspace opens the folder picker and applies it to the open thread,
// or to the home page when no thread is open.
func (a *App) ChooseWorkspace() {
	if a.win == nil {
		return
	}
	dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      a.win,
		Title:       "Choose a workspace",
		Directory:   true,
		ButtonLabel: "Use folder",
	})
	if err != nil || len(dirs) == 0 {
		return
	}
	dir := dirs[0]
	if a.threadID != "" && strings.HasPrefix(a.router.Path(), "/threads/") {
		a.updateThread(func(t *domain.Thread) { t.Workspace = dir })
		a.reviewWorkspace = dir
		a.refreshBranch(a.threadID, dir)
	} else {
		a.homeWorkspace = dir
		a.refreshBranch("", dir)
	}
	_ = a.store.SetSetting("default_workspace", dir)
	a.invalidate()
}

// OpenDataFolder opens the app data directory.
func (a *App) OpenDataFolder() { _ = mygo.Shell.OpenPath(a.paths.Dir) }

// OpenPluginsFolder opens the plugin directory.
func (a *App) OpenPluginsFolder() { _ = mygo.Shell.OpenPath(a.paths.Plugins) }

// ExportThread writes the open thread as Markdown.
func (a *App) ExportThread(id string) {
	if a.win == nil {
		return
	}
	t, err := a.store.GetThread(id)
	if err != nil {
		return
	}
	msgs, err := a.store.ListMessages(id)
	if err != nil {
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       "Export thread",
		DefaultPath: safeName(t.Title) + ".md",
		Filters:     []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}},
	})
	if err != nil || path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(ThreadMarkdown(t, msgs)), 0o644); err != nil {
		a.logger.Warn("export", "err", err)
	}
}

// ThreadMarkdown renders a thread as a Markdown document.
func ThreadMarkdown(t domain.Thread, msgs []domain.Message) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", t.Title)
	if t.Workspace != "" {
		fmt.Fprintf(&b, "Workspace: `%s`\n\n", t.Workspace)
	}
	for _, m := range msgs {
		switch m.Role {
		case domain.RoleUser:
			b.WriteString("## You\n\n")
			b.WriteString(m.Text())
			b.WriteString("\n\n")
		case domain.RoleAssistant:
			b.WriteString("## Poietica\n\n")
			b.WriteString(m.Text())
			b.WriteString("\n\n")
			for _, tc := range m.ToolCalls() {
				fmt.Fprintf(&b, "<details><summary>Tool: %s (%s)</summary>\n\n```json\n%s\n```\n\n", tc.Name, tc.Status, tc.Arguments)
				if tc.Result != "" {
					fmt.Fprintf(&b, "```\n%s\n```\n\n", tc.Result)
				}
				if tc.Error != "" {
					fmt.Fprintf(&b, "Error: %s\n\n", tc.Error)
				}
				b.WriteString("</details>\n\n")
			}
		}
	}
	return b.String()
}

func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return '-'
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "" {
		s = "thread"
	}
	if len([]rune(s)) > 60 {
		s = string([]rune(s)[:60])
	}
	return s
}

// --- engine events ----------------------------------------------------------

func (a *App) onEngineEvent(threadID string) {
	if a.win == nil {
		return
	}
	if !a.engine.Active(threadID) {
		a.win.Update(func() {
			a.ReloadThreads()
			a.reloadSideChat(threadID)
			if a.threadID == threadID {
				a.ReloadThread()
			}
			if a.threadID == threadID || threadID == "" {
				// completion may change the usage page
				a.refreshUsage()
			}
			if a.threadID == threadID && a.prefBool(preferences.KeyNotifyDone, "notify.on_complete", true) &&
				a.prefBool(preferences.KeyNotifySystem, "notify.system", true) && a.win != nil &&
				!a.win.IsFocused() && mygo.NotificationsSupported() {
				_ = mygo.NewNotification(mygo.NotificationOptions{
					Title: "对话已完成",
					Body:  a.thread.Title,
				}).Show()
			}
		})
		status := "completed"
		if runs, err := a.store.ListRuns(threadID, 1); err == nil && len(runs) > 0 {
			status = string(runs[0].Status)
		}
		go a.plugins.Emit("run.completed", map[string]any{
			"threadID": threadID, "status": status,
		})
		return
	}
	if a.threadID == threadID {
		a.autoOpenSubagents(threadID)
	}
	a.win.Invalidate()
	if a.syncScheduled.CompareAndSwap(false, true) {
		time.AfterFunc(150*time.Millisecond, func() {
			a.syncScheduled.Store(false)
			if a.win == nil {
				return
			}
			a.win.Update(func() {
				if a.threadID == threadID {
					a.ReloadThread()
				}
			})
		})
	}
}

func (a *App) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

// dispatch runs fn on the UI thread when a window exists, and directly in
// view tests.
func (a *App) dispatch(fn func()) {
	if a.win != nil {
		a.win.Update(fn)
		return
	}
	fn()
}

func (a *App) defaultWorkspace() string {
	if a.threadID != "" && a.thread.Workspace != "" {
		return a.thread.Workspace
	}
	return a.prefString(preferences.KeyWorkspace, "default_workspace", "")
}

// BeforeTool implements agent.ToolHooks through runtime plugin hooks.
func (a *App) BeforeTool(ctx context.Context, info agent.HookInfo) agent.HookResult {
	var out agent.HookResult
	results := a.plugins.Hooks("tool.before", map[string]any{
		"threadID": info.ThreadID, "runID": info.RunID, "callID": info.CallID,
		"tool": info.ToolName, "arguments": info.Arguments, "safety": string(info.Safety),
	})
	for _, r := range results {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		if deny, ok := m["deny"].(bool); ok && deny {
			out.Deny = true
			if reason, ok := m["reason"].(string); ok {
				out.Reason = reason
			}
		}
		if args, ok := m["arguments"].(string); ok && args != "" {
			out.Arguments = args
		}
	}
	return out
}

// AfterTool implements agent.ToolHooks through runtime plugin hooks.
func (a *App) AfterTool(ctx context.Context, info agent.HookInfo, result string, err error) {
	payload := map[string]any{
		"threadID": info.ThreadID, "runID": info.RunID, "callID": info.CallID,
		"tool": info.ToolName, "arguments": info.Arguments, "safety": string(info.Safety),
		"result": result,
	}
	if err != nil {
		payload["error"] = err.Error()
	}
	a.plugins.Hooks("tool.after", payload)
}

// OpenPalette opens the command palette.
func (a *App) OpenPalette() {
	a.palette.Open = true
	a.invalidate()
}

// GoHome shows the new-thread page of the new engine.
func (a *App) GoHome() {
	a.router.Push("/chat")
	a.invalidate()
}

// OpenSettings shows Settings.
func (a *App) OpenSettings() {
	a.router.Push("/settings/general")
	a.invalidate()
}

// --- plugin bridge ----------------------------------------------------------

// ListThreads implements plugins.Bridge.
func (a *App) ListThreads() []domain.Thread {
	list, err := a.store.ListThreads(domain.ThreadFilter{IncludeArchived: true})
	if err != nil {
		return nil
	}
	return list
}

// GetThread implements plugins.Bridge.
func (a *App) GetThread(id string) (domain.Thread, []domain.Message, error) {
	t, err := a.store.GetThread(id)
	if err != nil {
		return domain.Thread{}, nil, err
	}
	msgs, err := a.store.ListMessages(id)
	return t, msgs, err
}

// CreateThread implements plugins.Bridge.
func (a *App) CreateThread(title string) (domain.Thread, error) {
	t, err := a.store.CreateThread(domain.Thread{
		Title:        strings.TrimSpace(title),
		ProfileID:    a.activeProfile.ID,
		ApprovalMode: a.homeApproval,
		Mode:         domain.ModeChat,
	})
	if err == nil {
		a.ReloadThreads()
		a.invalidate()
	}
	return t, err
}

// SendMessage implements plugins.Bridge.
func (a *App) SendMessage(threadID, text string) error {
	if _, _, err := a.engine.Send(threadID, text); err != nil {
		return err
	}
	a.ReloadThreads()
	if threadID == a.threadID {
		a.ReloadThread()
	}
	a.plugins.Emit("message.user", map[string]any{"threadID": threadID, "text": text})
	a.invalidate()
	return nil
}

// Notify implements plugins.Bridge.
func (a *App) Notify(title, body string) {
	if a.win != nil && mygo.NotificationsSupported() {
		_ = mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body}).Show()
		return
	}
	a.logger.Info("notification", "title", title, "body", body)
}

// Invalidate implements plugins.Bridge.
func (a *App) Invalidate() { a.invalidate() }

// Log implements plugins.Bridge.
func (a *App) Log(pluginID, message string) {
	a.logger.Info("plugin", "id", pluginID, "message", message)
}

// --- helpers ----------------------------------------------------------------

func (a *App) refreshUsage() {
	u, err := a.store.SummarizeUsage(30)
	if err == nil {
		a.usage = u
		a.usageLoaded = true
	}
}

func relativeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d分钟", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d小时", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d天", int(d.Hours()/24))
	default:
		return t.Format("1月2日")
	}
}

func shortPath(p string) string {
	if p == "" {
		return "No workspace"
	}
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

func baseName(p string) string {
	if p == "" {
		return ""
	}
	return filepath.Base(p)
}
