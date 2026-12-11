// Package app holds Veylo's application state, wires the agent, store and
// plugin runtime together, and builds the Native UI shell.
package app

import (
	"context"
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
	"veylo/internal/agent/policy/shellparse"
	"veylo/internal/agent/session"
	"veylo/internal/agent/tasks"
	"veylo/internal/agent/tool"
	"veylo/internal/base/blob"
	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/base/logx"
	"veylo/internal/base/paths"
	"veylo/internal/base/secret"
	"veylo/internal/base/setting"
	"veylo/internal/contract"
	"veylo/internal/features/automation"
	"veylo/internal/features/conversation"
	chatview "veylo/internal/features/conversation/view"
	"veylo/internal/features/integrations"
	"veylo/internal/features/models"
	modelsettings "veylo/internal/features/models/settings"
	"veylo/internal/features/preferences"
	"veylo/internal/features/usage"
	"veylo/internal/features/workspace"
	"veylo/internal/locales"
	"veylo/internal/platform"
	"veylo/internal/plugin/grant"
	pluginhost "veylo/internal/plugin/host"
	"veylo/internal/plugin/mcp"
	"veylo/internal/plugin/view"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench"
	wcommand "veylo/internal/workbench/command"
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
	// Keychain overrides the credential backend; tests pass a memory backend so
	// they never touch the real OS keychain.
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

	secrets        *secret.Store
	blobs          *blob.Store
	composer       composerData
	pluginThemes   installedThemes
	shortcuts      map[string]string
	shortcutDrafts map[string]string
	uiZoom         float32
	// pixelScale is how many device pixels one DIP is on the display holding
	// the window. The theme divides one by it to get the hairline width.
	pixelScale float32

	// modules are the feature modules in construction order; Start runs forward
	// and Stop reverse, per the module contract.
	modules      []workbench.Module
	cmdReg       *wcommand.Registry
	shuttingDown bool

	conv       *conversation.Module
	convDB     *db.Handle
	convBus    *bus.Bus
	convBroker *chatBroker
	chatTools  *tool.Registry
	// agentTasks is shared by every chat and subagent runtime, so a task
	// started in one can be read or stopped from another through the same
	// registry the model sees.
	agentTasks *tasks.Registry
	// agentSlots bounds how many subagents run at once across the app.
	agentSlots  chan struct{}
	shellPS     *shellparse.PowerShellHelper
	uiTheme     *theme.Resolver
	uiDispatch  *dispatch.Dispatcher
	chat        conversation.State
	chatSession conversation.Session
	chatSub     *session.Subscription
	chatCancel  context.CancelFunc
	chatLive    *session.LiveState
	// chatFrames is the newest state the subscription has not shown yet. The
	// dispatcher keeps one posted function per frame, so the function reads
	// this instead of a batch it captured (see chatFrames).
	chatFrames chatFrames
	// chatModelPend defers a model-profile switch until the running turn ends,
	// so the session is rebuilt at the turn boundary the plan requires.
	chatModelPend bool
	// modelTrace is the dev inspector's in-memory record of provider calls.
	modelTrace modelTrace

	// The auxiliary dock beside the conversation card.
	dockAsk      *ui.Signal[string]
	sideChatView *chatview.SideChat
	dockURL      *ui.Signal[string]
	// The 轨迹 panel's toolbar: live search, recorded durations and the
	// three folds. They outlive the pane so reopening it keeps the view.
	traceQuery  *ui.Signal[string]
	traceActual *ui.Signal[bool]
	traceTurns  *ui.Signal[bool]
	traceCalls  *ui.Signal[bool]
	traceSubs   *ui.Signal[bool]
	// The conversation's view switch and the trajectory inspector: the
	// selected record (-1 for none), the detail tab, and the thinking fold.
	traceMode  *ui.Signal[string]
	traceSel   *ui.Signal[int]
	traceTab   *ui.Signal[string]
	traceThink *ui.Signal[bool]
	// traceScroll keeps the ledger's place when a selection remakes its rows.
	traceScroll   *ui.ScrollState
	dockPage      *mygo.WebView
	titleMenuOpen *ui.Signal[bool]
	modelMenuOpen *ui.Signal[bool]

	models     *models.Module
	modelState modelsettings.State

	// Appearance values are cached because the shell resolves the theme every
	// frame and must not read the database there.
	settingsReg      *setting.Registry
	settingsStore    *setting.Store
	pluginSettingsUI *settingsui.Builder
	prefs            *preferences.Module
	prefState        preferences.State

	autom *automation.Module
	auto  automation.State

	wsMod *workspace.Module
	ws    workspace.State

	plugins      *pluginhost.Host
	pluginView   *view.Model
	mcp          *mcp.Manager
	pluginGrants *grant.Store

	integrations *integrations.Module
	int          integrations.State

	usageMod *usage.Module
	usage    usage.State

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
	// routePath mirrors the router for views that react to navigation, and
	// uiRev changes whenever a page's state must be made anew.
	routePath *ui.Signal[string]
	uiRev     *ui.Signal[uint64]
	themeRev  *ui.Signal[uint64]
	uiCtx     *ui.Context

	// Every region is served from the slot registry; the app registers what it
	// owns and never keeps a parallel list.
	slots      *slot.Registry
	shellState *shell.State
	frame      *shell.Shell

	sidebarScroll   *ui.ScrollState
	sidebarSelected *ui.Signal[contract.ThreadID]
	sidebarRoute    string
	search          *ui.Signal[string]
	showArchived    *ui.Signal[bool]
	pendingAction   *rowAction

	searchOpen *ui.Signal[bool]
	// modelPane is the page the model popover shows: "band" (the effort rail)
	// or "list" (the model choices).
	modelPane *ui.Signal[string]
	// modelEffortIdx is the rail's position: the index of the active model's
	// effort in its levels.
	modelEffortIdx *ui.Signal[float64]

	homeWorkspace string
	homeMode      contract.Mode
	homeBranch    string
	chatBranch    string
	modeMenuOpen  *ui.Signal[bool]
	branchKey     string

	auditFilter *ui.Signal[string]
	renameOpen  *ui.Signal[bool]
	renameID    string
	renameText  *ui.Signal[string]

	deleteOpen *ui.Signal[bool]
	deleteID   string

	palette *command.State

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
		opts:    opts,
		paths:   paths,
		logger:  opts.Logger,
		secrets: secrets,
		router:  route.New("/"),
		int:     integrations.NewState(),
	}
	// The sidebar list writes its choice through this pointer. It must stay
	// stable: reassigning it every frame resets the user's click before
	// Changed can be read.
	a.dockAsk = ui.NewSignal("")
	a.sidebarScroll = ui.NewScrollState()
	a.search = ui.NewSignal("")
	a.searchOpen = ui.NewSignal(false)
	a.showArchived = ui.NewSignal(false)
	a.sidebarSelected = ui.NewSignal[contract.ThreadID]("")
	a.palette = command.NewState()
	a.palette.Label = locales.WbCommandPalette()
	a.dockURL = ui.NewSignal("")
	a.traceQuery = ui.NewSignal("")
	a.traceActual = ui.NewSignal(false)
	a.traceTurns = ui.NewSignal(false)
	a.traceCalls = ui.NewSignal(false)
	a.traceSubs = ui.NewSignal(false)
	a.traceMode = ui.NewSignal("chat")
	a.traceSel = ui.NewSignal(-1)
	a.traceTab = ui.NewSignal(traceTabOverview)
	a.traceThink = ui.NewSignal(true)
	a.traceScroll = ui.NewScrollState()
	a.routePath = ui.NewSignal(a.router.Path())
	a.uiRev = ui.NewSignal(uint64(0))
	a.themeRev = ui.NewSignal(uint64(0))
	// Navigation remakes the regions that depend on the route (the settings
	// sidebar, the dock's When conditions): a page that only draws is remade
	// by the shell's router binding, everything else by this invalidation.
	a.router.Subscribe(func(path string) {
		a.routePath.Set(path)
		a.invalidate()
	})
	a.auditFilter = ui.NewSignal("all")
	a.titleMenuOpen = ui.NewSignal(false)
	a.modelMenuOpen = ui.NewSignal(false)
	a.modelPane = ui.NewSignal("band")
	a.modelEffortIdx = ui.NewSignal[float64](0)
	a.modeMenuOpen = ui.NewSignal(false)
	a.renameOpen = ui.NewSignal(false)
	a.renameText = ui.NewSignal("")
	a.deleteOpen = ui.NewSignal(false)
	a.modelState.Model = *modelsettings.NewModel()
	a.modelState.MenuOpen = a.modelMenuOpen
	a.auto = automation.NewState()
	a.ws = workspace.NewState()
	a.usage = usage.NewState()

	a.wire()
	a.homeWorkspace = a.prefString(preferences.KeyWorkspace, "")
	a.prefState.Workspace = a.homeWorkspace
	a.homeMode = contract.ModeAsk
	if saved := contract.Mode(a.prefString(preferences.KeyDefaultMode, "")); saved.Valid() {
		a.homeMode = saved
	}
	return a, nil
}

// ApplyTheme hands the saved appearance to MyGo. Call it before App.Run;
// package tests that never run the app must not call it, because MyGo's
// theme module needs a running main loop.
func (a *App) ApplyTheme() { a.applyTheme() }

func (a *App) Paths() platform.Paths { return a.paths }

// AttachWindow binds the app to its window and sets the first title.
func (a *App) AttachWindow(win *mygo.Window) {
	a.win = win
	a.refreshPixelScale()
	win.OnMove(func() { mygo.RunOnMain(a.refreshPixelScale) })
	win.OnResize(func() { mygo.RunOnMain(a.refreshPixelScale) })
	a.uiDispatch = dispatch.New(dispatch.Options{
		Main:       func(fn func()) { mygo.RunOnMain(fn) },
		Invalidate: win.Invalidate,
		// Plan 3.6: a posted function must be an assignment. Dev builds report
		// one that runs over a millisecond before a frame is rebuilt.
		Dev: mygo.IsDev(),
		Warn: func(d time.Duration) {
			a.logger.Warn("dispatch: slow UI function", "duration", d)
		},
	})
	a.setTitle()
}

// SetWindowTitle updates the native window title after a language change.
func (a *App) SetWindowTitle(title string) {
	if a.win != nil && title != "" {
		a.win.SetTitle(title)
	}
}

func (a *App) View() func() { return a.view }

func (a *App) setTitle() {
	if a.win == nil {
		return
	}
	title := locales.WbAppName()
	if a.chat.Thread != "" {
		title = a.chatTitle(a.chat.Thread) + " — " + locales.WbAppName()
	}
	a.win.SetTitle(title)
}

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

func (a *App) SetThreadPinned(id string, pinned bool) {
	if a.conv != nil {
		_ = a.conv.SetPinned(context.Background(), contract.ThreadID(id), pinned)
	}
	a.reloadConvThreads()
	a.invalidate()
}

func (a *App) SetThreadArchived(id string, archived bool) {
	if a.conv != nil {
		_ = a.conv.SetArchived(context.Background(), contract.ThreadID(id), archived)
	}
	a.reloadConvThreads()
	a.invalidate()
}

func (a *App) DeleteThread(id string) {
	if a.conv != nil {
		_ = a.conv.Delete(context.Background(), contract.ThreadID(id))
	}
	if a.chat.Thread == id {
		a.chat.Thread = ""
		a.chat.Workspace = ""
		a.chatSession = nil
		a.router.Replace("/chat")
	}
	a.reloadConvThreads()
	a.invalidate()
}

func (a *App) RenameThread(id, current string) {
	a.renameID = id
	a.renameText.Set(current)
	a.renameOpen.Set(true)
}

func (a *App) applyRename() {
	name := strings.TrimSpace(a.renameText.Get())
	if name == "" || a.renameID == "" {
		a.renameOpen.Set(false)
		return
	}
	if a.conv != nil {
		_ = a.conv.Rename(context.Background(), contract.ThreadID(a.renameID), name)
	}
	a.renameOpen.Set(false)
	a.reloadConvThreads()
	if a.chat.Thread == a.renameID {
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
	if a.chat.Thread != "" && a.conv != nil {
		_ = a.conv.SetWorkspace(context.Background(), contract.ThreadID(a.chat.Thread), dir)
		a.chat.Workspace = dir
		a.reloadConvThreads()
	} else {
		a.homeWorkspace = dir
		a.prefState.Workspace = dir
	}
	if a.settingsStore != nil {
		_ = a.settingsStore.SetUser(context.Background(), preferences.KeyWorkspace, dir)
	}
	a.invalidate()
}

func (a *App) OpenDataFolder() { _ = mygo.Shell.OpenPath(a.paths.Dir) }

func (a *App) OpenPluginsFolder() { _ = mygo.Shell.OpenPath(a.paths.Plugins) }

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

func (a *App) defaultWorkspace() string {
	if a.chat.Thread != "" && a.chat.Workspace != "" {
		return a.chat.Workspace
	}
	return a.prefState.Workspace
}

func relativeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	// CLDR picks the words ("just now", "yesterday") and the plural forms;
	// the app only chooses the unit. The value is a whole number of units:
	// 25 hours is "1 day ago", not "1.073 days ago".
	locale := i18n.Locale()
	d := time.Since(t)
	opts := i18n.RelativeTimeOptions{Auto: true}
	whole := func(v float64) float64 { return float64(int(v)) }
	switch {
	case d < time.Minute:
		return i18n.FormatRelativeTime(locale, whole(-d.Seconds()), i18n.RelativeSecond, opts)
	case d < time.Hour:
		return i18n.FormatRelativeTime(locale, whole(-d.Minutes()), i18n.RelativeMinute, opts)
	case d < 24*time.Hour:
		return i18n.FormatRelativeTime(locale, whole(-d.Hours()), i18n.RelativeHour, opts)
	case d < 7*24*time.Hour:
		return i18n.FormatRelativeTime(locale, whole(-d.Hours()/24), i18n.RelativeDay, opts)
	case d < 30*24*time.Hour:
		return i18n.FormatRelativeTime(locale, whole(-d.Hours()/24/7), i18n.RelativeWeek, opts)
	case d < 365*24*time.Hour:
		return i18n.FormatRelativeTime(locale, whole(-d.Hours()/24/30), i18n.RelativeMonth, opts)
	default:
		return i18n.FormatRelativeTime(locale, whole(-d.Hours()/24/365), i18n.RelativeYear, opts)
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

func (a *App) invalidate() {
	bump := func() {
		if a.uiRev != nil {
			a.uiRev.Update(func(n uint64) uint64 { return n + 1 })
		}
		if a.win != nil {
			a.win.Invalidate()
		}
	}
	// Headless app tests have no window: bump straight away, so the next
	// Tester frame shows the change.
	if a.win == nil || a.uiCtx == nil {
		bump()
		return
	}
	a.uiCtx.Post(bump)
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

func layoutPaths(dataDir string) paths.Layout { return paths.New(dataDir) }
