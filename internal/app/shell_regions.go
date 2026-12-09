package app

// The app's side of the shell: every region the plan calls a slot is declared
// and filled here, and the window is drawn by workbench/shell. A contribution
// is the only way something reaches the interface; the app keeps no parallel
// list of pages, dock panels or sidebar sections.

import (
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	"veylo/internal/locales"
	"veylo/internal/ui/gallery"
	"veylo/internal/ui/pattern"
	"veylo/internal/workbench"
	"veylo/internal/workbench/shell"
	"veylo/internal/workbench/slot"
)

// initShell declares the slots and registers what the app owns, then builds the
// window frame.
func (a *App) initShell() {
	a.slots = slot.New()
	if mygo.IsDev() {
		// Plan 4.8: a render contribution is a pure view. Report the first
		// frame of each contribution that spends over 2ms on the UI thread.
		reported := map[string]bool{}
		a.slots.ReportRender(func(id string, d time.Duration) {
			if reported[id] {
				return
			}
			reported[id] = true
			a.logger.Warn("slot render over budget", "slot", id, "duration", d)
		})
	}
	a.reloadSlotPreferences()
	a.shellState = &shell.State{SidebarOpen: true, ExpandedGroups: map[string]bool{}}
	for _, decl := range []struct {
		id   contract.SlotID
		spec slot.Spec
	}{
		{contract.SlotSidebarSection, slot.Spec{}},
		{contract.SlotSidebarFooter, slot.Spec{Cardinality: slot.Cardinality{Kind: slot.Overflow, N: 3}}},
		{contract.SlotStatusbarItem, slot.Spec{Groups: []string{contract.GroupLeading, contract.GroupTrailing}}},
		{contract.SlotDockPanel, slot.Spec{}},
		{contract.SlotRoutePage, slot.Spec{}},
		{contract.SlotComposerToolbar, slot.Spec{Groups: []string{contract.GroupLeading, contract.GroupTrailing}}},
		{contract.SlotComposerMention, slot.Spec{}},
		{contract.SlotComposerSlash, slot.Spec{}},
		{contract.SlotComposerAttachment, slot.Spec{}},
		{contract.SlotThreadHeaderAction, slot.Spec{Cardinality: slot.Cardinality{Kind: slot.Overflow, N: 3}}},
		{contract.SlotMessageAction, slot.Spec{Cardinality: slot.Cardinality{Kind: slot.Overflow, N: 4}}},
		{contract.SlotToolRenderer, slot.Spec{Cardinality: slot.Cardinality{Kind: slot.PerKey}}},
		{contract.SlotSettingsPage, slot.Spec{Groups: []string{
			contract.GroupSettingsApp, contract.GroupSettingsExtensions, contract.GroupSettingsSystem,
		}}},
	} {
		if err := a.slots.Declare(decl.id, decl.spec); err != nil {
			a.logger.Warn("declare slot", "slot", decl.id, "err", err)
		}
	}

	// Modules contribute their own regions in construction order: conversation
	// owns the thread sidebar and side-chat pane, workspace the file/review/
	// terminal panes, models the composer picker, preferences its settings
	// pages, and the bundled extensions theirs through the same contract.
	for _, module := range a.modules {
		module.Contribute(a.slots)
	}
	for _, module := range a.bundledMods {
		if contributor, ok := module.(interface{ Contribute(*workbench.Registry) }); ok {
			contributor.Contribute(a.slots)
		}
	}

	a.loadShortcuts()
	a.initCommands()
	a.shortcutDrafts = map[string]string{}
	for _, spec := range shortcutSpecs() {
		a.shortcutDrafts[spec.ID] = a.shortcuts[spec.ID]
	}
	a.registerAppRoutePages()
	a.registerAppSettingsPages()
	a.registerShortcutPage()
	a.registerSidebarContributions()
	a.registerDockContributions()
	a.registerSurfaceContributions()
	a.registerDebugPanels()
	a.syncPluginPanels()
	// The static registry is final here; plugin contributions may still come
	// and go through the dynamic path.
	a.slots.Freeze()

	a.frame = &shell.Shell{
		State:     a.shellState,
		Router:    a.router,
		Slots:     a.slots,
		Resolver:  a.uiTheme,
		InputsFor: a.chatThemeInputs,
		Context:   a.slotContext,
		ChromeStart: func() {
			// The key is stable for automation and tests: the chrome is remade
			// as the shell's state changes.
			shellIconButton("app.sidebar", "sidebar", locales.WbToggleSidebar(), shell.IconButton, !a.shellState.SidebarOpen, func() {
				a.shellState.SidebarOpen = !a.shellState.SidebarOpen
				a.shellState.Refresh()
				a.invalidate()
			})
		},
		ChromeEnd: a.windowControls,
		// A pane the shell opens from its launcher or add menu has the same
		// first-use load as a shortcut that reaches the app directly.
		OnDockTabOpen: a.loadDockPanel,
		// The dock toggle belongs to the window corner, not to the card that
		// shrinks when the dock opens.
		DockToggle:      a.windowDockToggle,
		DockToggleShown: a.windowDockToggleShown,
		Overlays: func() {
			a.commandPalette()
			a.dialogs()
		},
	}
}

// slotContext reports the values every When expression may read.
func (a *App) slotContext() slot.Context {
	path := a.router.Path()
	values := map[string]string{
		"settings.open":      boolString(strings.HasPrefix(path, "/settings")),
		"dock.surface":       boolString(a.onChatRoute()),
		contract.CtxDevBuild: boolString(mygo.IsDev()),
	}
	if a.chat.Thread != "" {
		values[contract.CtxThreadActive] = "true"
	}
	if a.chat.View.Busy.Peek() {
		values[contract.CtxThreadRunning] = "true"
	}
	if a.chat.Thread == "" {
		values[contract.CtxThreadEmpty] = "true"
	}
	if a.defaultWorkspace() != "" {
		values[contract.CtxWorkspaceOpen] = "true"
	}
	values[contract.CtxWorkspaceGit] = boolString(a.ws.View.IsGit.Peek())
	if a.ws.Workspace.Trusted {
		values[contract.CtxWorkspaceTrust] = "true"
	}
	values[contract.CtxComposerFocused] = boolString(a.chat.View.ComposerFocused.Peek())
	if strings.TrimSpace(a.chat.Draft) != "" {
		values[contract.CtxComposerEmpty] = "false"
	} else {
		values[contract.CtxComposerEmpty] = "true"
	}
	values[contract.CtxDockOpen] = boolString(a.shellState != nil && a.shellState.DockOpen)
	return slot.ContextFrom(contract.ThreadID(a.chat.Thread), contract.WorkspaceID(a.defaultWorkspace()), values)
}

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// onChatRoute reports whether the conversation surface is showing, which is
// where the dock belongs.
func (a *App) onChatRoute() bool {
	path := a.router.Path()
	return path == "/" || strings.HasPrefix(path, "/chat") || strings.HasPrefix(path, "/threads/")
}

// syncShellState follows the app's own navigation state into the shell.
func (a *App) syncShellState() {
	a.shellState.DockOpen = a.shellState.DockWanted && a.onChatRoute()
	if !a.shellState.DockOpen {
		a.shellState.DockFullscreen = false
	}
}

// registerAppRoutePages registers one page per route. A key ending in "/*"
// matches its prefix, so a detail page does not need a contribution per ID.
func (a *App) registerAppRoutePages() {
	add := func(key string, rank int, render func()) {
		_ = a.slots.Add(slot.Contribution{
			ID: "app.page." + slug(key), Slot: contract.SlotRoutePage, Key: key,
			Rank: rank, Source: slot.Builtin,
			Render: func(_ slot.Context) ui.Element {
				render()
				return ui.Element{}
			},
		})
	}
	// The route pages only draw. Their models are prepared in tick, outside
	// the view body, because preparing writes signals.
	add("/", 10, a.drawChatHome)
	add("/chat", 11, a.drawChatHome)
	add("/chat/*", 12, a.drawChatThread)
	add("/threads/*", 13, a.drawChatThread)
	add("/settings", 19, a.settingsRoutePage)
	add("/settings/*", 20, a.settingsRoutePage)
	add("/plugins", 30, func() { a.integrationsNewPage("plugins") })
	add("/automations", 31, func() { a.automationsNewPage() })
	add("/workspace", 32, func() { a.workspacePage(0) })
	add("/review", 33, func() { a.workspacePage(1) })
	add("/terminal", 34, func() { a.workspacePage(2) })
	if mygo.IsDev() {
		add("/gallery", 40, func() {
			(&gallery.Gallery{Resolver: a.uiTheme}).View()
		})
	}
	add("*", 90, a.notFoundPage)
}

func slug(key string) string {
	out := strings.TrimPrefix(key, "/")
	out = strings.ReplaceAll(out, "/*", ".detail")
	out = strings.ReplaceAll(out, "/", ".")
	if out == "" {
		return "home"
	}
	return out
}

func (a *App) settingsRoutePage() {
	section := strings.TrimPrefix(a.router.Path(), "/settings/")
	section = strings.Split(section, "/")[0]
	if section == "" {
		section = "general"
	}
	ctx := a.slotContext()
	for _, page := range a.slots.Contributions(contract.SlotSettingsPage, ctx) {
		if page.Key == section && page.Render != nil {
			page.Render(ctx)
			return
		}
	}
	pattern.EmptyState(pattern.EmptyStateProps{
		Icon: "settings", Title: locales.WbNoPageForRoute(), Description: section,
	})
}

func (a *App) notFoundPage() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text("Page not found").Style(s.FontSize(18), s.FontWeight(s.Bold))
		ui.Button("Go home").OnClick(func() {
			a.router.Push("/")
		})
	})
}

// registerAppSettingsPages registers the pages the app itself owns. Feature and
// bundled pages register their own.
func (a *App) registerAppSettingsPages() {
	add := func(section, title, icon, group string, rank int, render func()) {
		_ = a.slots.Add(slot.Contribution{
			ID: "app.settings." + section, Slot: contract.SlotSettingsPage, Key: section,
			Title: title, Icon: icon, Group: group, Rank: rank, Source: slot.Builtin,
			Render: func(_ slot.Context) ui.Element {
				render()
				return ui.Element{}
			},
		})
	}
	add("providers", locales.WbNavProviders(), "sparkles", contract.GroupSettingsApp, 60, func() {
		if !a.renderModelsSettingsPage("providers") {
			a.missingPage("providers")
		}
	})
	add("roles", locales.WbNavRoles(), "cpu", contract.GroupSettingsApp, 70, func() {
		if !a.renderModelsSettingsPage("roles") {
			a.missingPage("roles")
		}
	})
	add("plugins", locales.WbPlugins(), "plugins", contract.GroupSettingsExtensions, 10, func() {
		if !a.renderIntegrationsPage("plugins") {
			a.missingPage("plugins")
		}
	})
	add("skills", locales.WbNavSkills(), "package", contract.GroupSettingsExtensions, 20, func() {
		if !a.renderIntegrationsPage("skills") {
			a.missingPage("skills")
		}
	})
	add("mcp", "MCP", "plug", contract.GroupSettingsExtensions, 30, func() {
		if !a.renderIntegrationsPage("mcp") {
			a.missingPage("mcp")
		}
	})
	add("subagents", locales.WbNavSubagents(), "cpu", contract.GroupSettingsExtensions, 40, func() {
		if !a.renderIntegrationsPage("subagents") {
			a.missingPage("subagents")
		}
	})
	add("usage", locales.WbNavUsage(), "chart", contract.GroupSettingsSystem, 10, a.usageSettingsPage)
	add("archived", locales.WbArchived(), "archive", contract.GroupSettingsSystem, 20, a.archivedPage)
}

func (a *App) missingPage(section string) {
	pattern.EmptyState(pattern.EmptyStateProps{
		Icon: "settings", Title: locales.WbNoPageForRoute(), Description: section,
	})
}

func (a *App) settingsNavGroups() [][]slot.Contribution {
	pages := a.slots.Contributions(contract.SlotSettingsPage, a.slotContext())
	var groups [][]slot.Contribution
	last := ""
	for _, page := range pages {
		if len(groups) == 0 || page.Group != last {
			groups = append(groups, nil)
			last = page.Group
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], page)
	}
	return groups
}

func (a *App) registerSidebarContributions() {
	_ = a.slots.Add(slot.Contribution{
		ID: "app.sidebar.settings", Slot: contract.SlotSidebarSection,
		When: "settings.open", Source: slot.Builtin,
		Render: func(_ slot.Context) ui.Element {
			a.settingsSidebar()
			return ui.Element{}
		},
	})
	_ = a.slots.Add(slot.Contribution{
		ID: "app.footer.help", Slot: contract.SlotSidebarFooter, Source: slot.Builtin,
		Render: func(_ slot.Context) ui.Element {
			shellIconButton("", "help", locales.WbHelpAbout(), shell.IconButton,
				strings.HasPrefix(a.router.Path(), "/settings/about"), func() {
					a.router.Push("/settings/about")
				})
			return ui.Element{}
		},
	})
	_ = a.slots.Add(slot.Contribution{
		ID: "app.footer.settings", Slot: contract.SlotSidebarFooter, Source: slot.Builtin,
		Render: func(_ slot.Context) ui.Element {
			shellIconButton("app.settings", "settings", locales.WbSettings(), shell.IconButton,
				strings.HasPrefix(a.router.Path(), "/settings"), func() {
					a.router.Push("/settings/general")
				})
			return ui.Element{}
		},
	})
}

// registerDockContributions puts every dock panel in shell.dock.panel. Plugin
// panels are added and removed as plugins change.
func (a *App) registerDockContributions() {
	add := func(id, title, iconName string, rank int, render func()) {
		_ = a.slots.Add(slot.Contribution{
			ID: id, Slot: contract.SlotDockPanel, Title: title, Icon: iconName, Rank: rank,
			When: "dock.surface", Source: slot.Builtin,
			Render: func(_ slot.Context) ui.Element {
				render()
				return ui.Element{}
			},
		})
	}
	// The conversation and workspace panes are registered by their own
	// modules; the browser is the app's, because it needs a window web view.
	add("app.dock.browser", locales.ConvDockBrowser(), "globe", 50, a.dockBrowser)
}

func (a *App) dockPanelIndex(id string) int {
	for i, contrib := range a.slots.Contributions(contract.SlotDockPanel, a.slotContext()) {
		if contrib.ID == id {
			return i
		}
	}
	return -1
}

func (a *App) openDockPanel(id string) {
	if a.dockPanelIndex(id) < 0 {
		return
	}
	a.shellState.OpenDockTab(id)
	a.shellState.DockWanted = true
	a.syncShellState()
	a.loadDockPanel(id)
}
