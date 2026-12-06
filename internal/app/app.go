// Package app holds Veylo's application state, wires the agent, store and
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
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/egoist/mygo/i18n"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/session"
	"veylo/internal/agent/tool"
	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/base/logx"
	"veylo/internal/base/paths"
	"veylo/internal/base/secret"
	"veylo/internal/base/setting"
	"veylo/internal/contract"
	"veylo/internal/features/automation"
	automationview "veylo/internal/features/automation/view"
	"veylo/internal/features/conversation"
	chatview "veylo/internal/features/conversation/view"
	"veylo/internal/features/integrations"
	integrationsview "veylo/internal/features/integrations/view"
	"veylo/internal/features/models"
	modelsettings "veylo/internal/features/models/settings"
	"veylo/internal/features/preferences"
	"veylo/internal/features/usage"
	usageview "veylo/internal/features/usage/view"
	"veylo/internal/features/workspace"
	workspaceview "veylo/internal/features/workspace/view"
	"veylo/internal/locales"
	"veylo/internal/platform"
	"veylo/internal/plugin/grant"
	pluginhost "veylo/internal/plugin/host"
	"veylo/internal/plugin/mcp"
	"veylo/internal/plugin/view"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/dispatch"
	"veylo/internal/workbench/route"
	"veylo/internal/workbench/settingsui"
	"veylo/internal/workbench/shell"
	"veylo/internal/workbench/slot"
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

	secrets *secret.Store

	// New architecture: conversation module, its runtime and the chat surface.
	conv          *conversation.Module
	convDB        *db.Handle
	convBus       *bus.Bus
	convBroker    *chatBroker
	convThreads   []conversation.Thread
	chatTools     *tool.Registry
	uiTheme       *theme.Resolver
	uiDispatch    *dispatch.Dispatcher
	chatView      chatview.Model
	chatSession   conversation.Session
	chatSub       *session.Subscription
	chatCancel    context.CancelFunc
	chatLive      *session.LiveState
	chatDraft     string
	chatErr       string
	chatNotice    string
	chatOpening   bool
	chatPending   contract.ThreadID
	chatThreadID  string
	chatWorkspace string

	// The auxiliary dock beside the conversation card. Its state is the
	// panel strip (which tabs are open, which one shows), and its width,
	// full-screen flag and the panels' own drafts live beside it.
	dockAsk       string
	dockURL       string
	dockPage      *mygo.WebView
	titleMenuOpen bool

	// Model profiles owned by features/models.
	models        *models.Module
	modelProfiles []models.Profile
	modelRoles    map[models.Role]string
	modelActiveID string
	modelMenuOpen bool
	modelSettings modelsettings.Model

	// Preferences feature. Appearance values are cached because the shell
	// resolves the theme every frame and must not read the database there.
	settingsReg      *setting.Registry
	settingsStore    *setting.Store
	pluginSettingsUI *settingsui.Builder
	prefs            *preferences.Module
	appearMode       string
	appearContrast   string
	appearFollow     bool
	appearLoaded     bool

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

	// Plugin host, panel snapshots and MCP servers.
	plugins      *pluginhost.Host
	pluginView   *view.Model
	mcp          *mcp.Manager
	pluginGrants *grant.Store

	// Integrations feature.
	integrations *integrations.Module
	intView      integrationsview.Model
	intLoaded    map[string]bool
	intLoading   map[string]bool

	// Usage feature.
	usageMod        *usage.Module
	usageData       usageview.PageData
	usageNewLoaded  bool
	usageNewLoading bool

	// pendingChat holds UI updates posted before a window exists (view tests).
	pendingChatMu sync.Mutex
	pendingChat   []func()
	// chatProviderOverride lets tests supply a provider without credentials.
	chatProviderOverride func() (llm.Provider, llm.ModelInfo, error)
	bundledModels        profileTracker
	bundled              []bundledPage
	bundledMods          []moduleLifecycle

	router *route.Router
	win    *mygo.Window

	// The shell's slot registry and its window state. Every region the plan
	// calls a slot (route pages, settings pages, dock panels, sidebar sections)
	// is served from here; the app registers what it owns and never keeps a
	// parallel list.
	slots      *slot.Registry
	shellState *shell.State
	frame      *shell.Shell
	dockWanted bool

	sidebarList     ui.ListState
	sidebarSelected int
	sidebarRoute    string
	search          string
	showArchived    bool
	pendingAction   *rowAction

	sidebarOpen      bool
	searchOpen       bool
	expandedGroups   map[string]bool
	lastTurnDuration time.Duration
	postureOpen      bool
	modelOpen        bool
	// modelPane is the page the model popover shows: "band" (the effort rail)
	// or "list" (the model choices), as Veylo's two-pane selector.
	modelPane string
	// modelEffortIdx is the rail's position, the index of the active model's
	// effort in its levels.
	modelEffortIdx float64

	homeWorkspace string
	homeDraft     string
	homeMode      contract.Mode
	homeBranch    string
	chatBranch    string
	modeMenuOpen  bool
	branchKey     string

	renameOpen bool
	renameID   string
	renameText string

	deleteOpen bool
	deleteID   string

	commands []command.Item
	palette  command.State

	closing context.CancelFunc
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
	layout := layoutPaths(opts.DataDir)
	secrets, secErr := secret.Open(secret.Options{
		Dir:      layout.Secrets,
		Redactor: opts.Redactor,
		Keychain: opts.Keychain,
	})
	if secErr != nil {
		return nil, secErr
	}
	a := &App{
		opts:           opts,
		paths:          paths,
		logger:         opts.Logger,
		secrets:        secrets,
		router:         route.New("/"),
		intLoaded:      map[string]bool{},
		intLoading:     map[string]bool{},
		expandedGroups: map[string]bool{},
		sidebarOpen:    true,
	}
	// The sidebar list writes its choice through this pointer. It must stay
	// stable: reassigning it every frame resets the user's click before
	// Changed can be read.
	a.sidebarSelected = -1
	a.sidebarList.Selected = &a.sidebarSelected
	a.palette = command.State{Label: "Commands"}

	a.initChat()
	a.initBundled()
	a.initShell()
	a.homeWorkspace = a.prefString(preferences.KeyWorkspace, "")
	a.homeMode = contract.ModeAsk
	if saved := contract.Mode(a.prefString("default_mode", "")); saved.Valid() {
		a.homeMode = saved
	}
	return a, nil
}

// ApplyTheme hands the saved appearance to MyGo. Call it before App.Run;
// package tests that never run the app must not call it, because MyGo's
// theme module needs a running main loop.
func (a *App) ApplyTheme() { a.applyTheme() }

// Store returns the app's store.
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
	a.recoverChildren(ctx)
	for _, module := range a.bundledMods {
		_ = module.Start(ctx)
	}
	a.startPlugins(ctx)
}

// Close stops runs, the watcher and the store.
func (a *App) Close() {
	if a.closing != nil {
		a.closing()
	}
	for i := len(a.bundledMods) - 1; i >= 0; i-- {
		_ = a.bundledMods[i].Stop(context.Background())
	}
	a.closePlugins()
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
}

// View returns the window content.
func (a *App) View() func(c *ui.Context) { return a.view }

// --- data loading -----------------------------------------------------------

// ReloadThread reloads the open thread and its messages.
func (a *App) setTitle() {
	if a.win == nil {
		return
	}
	title := locales.WbAppName()
	if a.chatThreadID != "" {
		title = a.chatTitle(a.chatThreadID) + " — " + locales.WbAppName()
	}
	a.win.SetTitle(title)
}

// updateThread applies fn to the open thread and persists it.
func (a *App) ForkThread(id string, seq int64) {
	if a.conv == nil {
		return
	}
	upTo := uint64(0)
	if seq > 0 {
		upTo = uint64(seq)
	}
	fork, err := a.conv.Fork(context.Background(), contract.ThreadID(id), upTo, "")
	if err != nil {
		a.logger.Warn("fork", "err", err)
		return
	}
	a.reloadConvThreads()
	a.OpenChat(string(fork), true)
}

// SetThreadPinned toggles a thread's pin.
func (a *App) SetThreadPinned(id string, pinned bool) {
	if a.conv != nil {
		_ = a.conv.SetPinned(context.Background(), contract.ThreadID(id), pinned)
	}
	a.reloadConvThreads()
	a.invalidate()
}

// SetThreadArchived toggles a thread's archive flag.
func (a *App) SetThreadArchived(id string, archived bool) {
	if a.conv != nil {
		_ = a.conv.SetArchived(context.Background(), contract.ThreadID(id), archived)
	}
	a.reloadConvThreads()
	a.invalidate()
}

// DeleteThread removes a thread and leaves its page.
func (a *App) DeleteThread(id string) {
	if a.conv != nil {
		_ = a.conv.Delete(context.Background(), contract.ThreadID(id))
	}
	if a.chatThreadID == id {
		a.chatThreadID = ""
		a.chatWorkspace = ""
		a.chatSession = nil
		a.router.Replace("/chat")
	}
	a.reloadConvThreads()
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
	if a.conv != nil {
		_ = a.conv.Rename(context.Background(), contract.ThreadID(a.renameID), name)
	}
	a.renameOpen = false
	a.reloadConvThreads()
	if a.chatThreadID == a.renameID {
		a.setTitle()
	}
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
	if a.chatThreadID != "" && a.conv != nil {
		_ = a.conv.SetWorkspace(context.Background(), contract.ThreadID(a.chatThreadID), dir)
		a.chatWorkspace = dir
		a.reloadConvThreads()
	} else {
		a.homeWorkspace = dir
	}
	if a.settingsStore != nil {
		_ = a.settingsStore.SetUser(context.Background(), preferences.KeyWorkspace, dir)
	}
	a.invalidate()
}

func (a *App) OpenDataFolder() { _ = mygo.Shell.OpenPath(a.paths.Dir) }

// OpenPluginsFolder opens the plugin directory.
func (a *App) OpenPluginsFolder() { _ = mygo.Shell.OpenPath(a.paths.Plugins) }

// ExportThread writes a thread as Markdown.
func (a *App) ExportThread(id string) {
	if a.win == nil || a.conv == nil {
		return
	}
	text, err := a.conv.Markdown(context.Background(), contract.ThreadID(id))
	if err != nil {
		a.logger.Warn("export", "err", err)
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       "Export thread",
		DefaultPath: safeName(a.chatTitle(id)) + ".md",
		Filters:     []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}},
	})
	if err != nil || path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		a.logger.Warn("export", "err", err)
	}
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

// --- plugin bridge ----------------------------------------------------------

// ListThreads implements plugins.Bridge.
func (a *App) defaultWorkspace() string {
	if a.chatThreadID != "" && a.chatWorkspace != "" {
		return a.chatWorkspace
	}
	return a.prefString(preferences.KeyWorkspace, "")
}

func relativeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return locales.WbJustNow()
	case d < time.Hour:
		return locales.WbMinutesAgo(fmt.Sprint(int(d.Minutes())))
	case d < 24*time.Hour:
		return locales.WbHoursAgo(fmt.Sprint(int(d.Hours())))
	case d < 7*24*time.Hour:
		return locales.WbDaysAgo(fmt.Sprint(int(d.Hours() / 24)))
	default:
		return i18n.FormatDate(i18n.Locale(), t, i18n.DateOptions{Skeleton: "MMMd"})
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

// invalidate asks the window to draw another frame.
func (a *App) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

// dispatch runs fn on the UI thread, coalesced by the frame dispatcher.
func (a *App) dispatch(fn func()) {
	if a.uiDispatch != nil {
		a.uiDispatch.Post(fn)
		return
	}
	a.pendingChatMu.Lock()
	a.pendingChat = append(a.pendingChat, fn)
	a.pendingChatMu.Unlock()
}

// layoutPaths is the data-directory layout for this app instance.
func layoutPaths(dataDir string) paths.Layout { return paths.New(dataDir) }
