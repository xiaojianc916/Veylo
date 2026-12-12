package app

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/contract"
	"veylo/internal/features/conversation"
	chatview "veylo/internal/features/conversation/view"
	"veylo/internal/features/preferences"
	"veylo/internal/locales"
	iconset "veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/shell"
)

func (a *App) view() {
	c := ui.Current()
	a.uiCtx = c
	if a.uiZoom > 0 {
		c.SetZoom(a.uiZoom)
	}
	// The app's state updates run in a Watch's apply, never in the view body:
	// the body only reads. It runs once as the window mounts and again after
	// each invalidate (which bumps uiRev).
	ui.Watch(func() uint64 { return a.uiRev.Get() }, func(_, _ uint64) {
		a.tick()
	})
	ui.Dynamic(func() {
		a.themeRev.Get()
		if a.frame != nil {
			a.frame.View()
		}
	})
}

func (a *App) tick() {
	a.drainPendingChat()
	a.prepareRoute()
	a.syncSidebarSelection(a.router.Path(), a.buildSidebarEntries())
	a.syncShellState()
	if a.onChatRoute() && a.shellState != nil {
		a.shellState.DockWanted = a.shellState.DockOpen
	}
	a.applyPending()
	if a.shellState != nil {
		a.shellState.Refresh()
	}
}

// prepareRoute fills the open route's model before the frame draws it. It
// writes signals, so it runs from tick (a Watch apply) and never from a view
// body; the route pages themselves only draw.
func (a *App) prepareRoute() {
	path := a.router.Path()
	switch {
	case path == "/" || path == "/chat":
		a.prepareChatHome()
	case strings.HasPrefix(path, "/chat/"):
		a.prepareChatThread(strings.TrimPrefix(path, "/chat/"))
	case strings.HasPrefix(path, "/threads/"):
		a.prepareChatThread(strings.TrimPrefix(path, "/threads/"))
	case path == "/workspace":
		a.prepareWorkspacePage(0)
	case path == "/review":
		a.prepareWorkspacePage(1)
	case path == "/terminal":
		a.prepareWorkspacePage(2)
	case path == "/plugins":
		a.prepareIntegrationsPage("plugins")
	case path == "/settings/usage":
		a.prepareUsagePage()
	case strings.HasPrefix(path, "/settings/"):
		section := strings.TrimPrefix(path, "/settings/")
		section = strings.Split(section, "/")[0]
		a.prepareIntegrationsPage(section)
		if section == "providers" || section == "roles" {
			a.prepareModelsSettingsPage()
		}
	case path == "/automations":
		a.prepareAutomationsPage()
	}
}

func (a *App) windowControls() {
	a.windowButton("minimize", locales.WbMinimize(), false, func() {
		if a.win != nil {
			a.win.Minimize()
		}
	})
	a.windowButton("maximize", locales.WbMaximize(), false, func() {
		if a.win != nil {
			a.win.ToggleMaximize()
		}
	})
	a.windowButton("close", locales.WbClose(), true, func() {
		if a.win != nil {
			a.win.Close()
		}
	})
}

func (a *App) windowButton(iconName, label string, closeButton bool, onClick func()) {
	t := theme.T()
	b := ui.ButtonBase().Group().Style(
		s.Width(shell.ChromeButtonWidth), s.Height(shell.ChromeHeight),
		s.Radius(0), s.Align(s.Center), s.Justify(s.Center),
	).Label(label)
	if closeButton {
		b = b.Style(
			s.Hover(s.Background(t.Color.CloseHover)),
			s.Pressed(s.Background(t.Color.CloseHover)),
		)
	} else {
		b = b.Style(
			s.Hover(s.Background(t.Color.State.Hover)),
			s.Pressed(s.Background(t.Color.State.Pressed)),
		)
	}
	ink := t.Color.Fg.Default
	b.Children(func() {
		icon := ui.Icon(iconset.SVG(iconset.Name(iconName))).Style(s.FontSize(12), s.TextColor(ink))
		if closeButton {
			icon = icon.Style(s.GroupHover(s.TextColor(s.Hex("#ffffff"))))
		}
		_ = icon
	})
	b.OnClick(onClick)
}

func (a *App) sidebarModel() *chatview.Sidebar {
	path := a.router.Path()
	entries := a.buildSidebarEntries()
	a.syncSidebarSelection(path, entries)
	return &chatview.Sidebar{
		Nav: []chatview.SidebarNav{
			{Label: locales.WbNewChat(), Icon: iconset.Compose, Active: path == "/chat" || path == "/", OnClick: func() { a.router.Push("/chat") }},
			{Label: locales.WbPlugins(), Icon: iconset.Plugins, Active: strings.HasPrefix(path, "/plugins"), OnClick: func() { a.router.Push("/plugins") }},
			{Label: locales.WbAutomations(), Icon: iconset.Clock, Active: strings.HasPrefix(path, "/automations"), OnClick: func() { a.router.Push("/automations") }},
		},
		Projects: locales.WbProjects(), SearchHint: "Search threads",
		SearchLabel: locales.WbSearchThreads(), FilterLabel: locales.WbShowOptions(), NewLabel: locales.WbNewChat(),
		Entries: entries, List: a.sidebarScroll, Selected: a.sidebarSelected,
		Search: a.search, SearchOpen: a.searchOpen, ShowArchived: a.showArchived,
		OnSearch: func() {
			open := !a.searchOpen.Peek()
			a.searchOpen.Set(open)
			if !open {
				a.search.Set("")
			}
		},
		OnFilter:     func() { a.showArchived.Set(!a.showArchived.Peek()) },
		OnNew:        func() { a.router.Push("/chat") },
		OnOpenThread: func(id contract.ThreadID) { a.OpenChat(string(id), true) },
		OnMore: func(id contract.ThreadID) {
			a.shellState.ExpandedGroups["more:"+strings.TrimPrefix(string(id), "more:")] = true
		},
		OnAction: func(kind string, id contract.ThreadID) { a.requestAction(kind, string(id), 0) },
	}
}

func (a *App) sideChatModel() *chatview.SideChat {
	m := a.sideChatView
	if m == nil {
		m = chatview.NewSideChat()
		m.OnSend = func(text string) { a.sendChat(text) }
		m.OnAttach = a.ChooseWorkspace
		a.sideChatView = m
	}
	var lines []chatview.SideChatLine
	msgs := a.chat.View.Projection.Peek().Messages
	shown := 0
	for i := len(msgs) - 1; i >= 0 && shown < 4; i-- {
		text := messagePlain(msgs[i].Parts)
		if strings.TrimSpace(text) == "" {
			continue
		}
		shown++
		role := locales.ConvDockYou()
		if msgs[i].Role == core.RoleAssistant {
			role = a.chat.View.ModelName.Peek()
			if role == "" {
				role = locales.ConvDockAssistant()
			}
		}
		lines = append([]chatview.SideChatLine{{Role: role, Text: text}}, lines...)
	}
	m.Lines.Set(lines)
	m.Draft = a.dockAsk
	m.Running.Set(a.chat.View.Busy.Peek())
	return m
}

func (a *App) syncSidebarSelection(path string, entries []chatview.SidebarEntry) {
	if a.sidebarRoute == path {
		return
	}
	a.sidebarRoute = path
	if idx := a.currentSidebarIndex(entries); idx >= 0 && idx < len(entries) {
		a.sidebarSelected.Set(entries[idx].ID)
		return
	}
	a.sidebarSelected.Set("")
}

func messagePlain(parts []core.Part) string {
	var b strings.Builder
	for _, p := range parts {
		if p.Kind == core.PartText {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func (a *App) buildSidebarEntries() []chatview.SidebarEntry {
	var items []chatview.SidebarEntry
	addHeader := func(id, title string) {
		items = append(items, chatview.SidebarEntry{ID: contract.ThreadID("header:" + id), Kind: "header", Title: title})
	}
	query := strings.ToLower(strings.TrimSpace(a.search.Peek()))
	match := func(t conversation.Thread) bool {
		if query == "" {
			return true
		}
		return strings.Contains(strings.ToLower(t.Title), query) ||
			strings.Contains(strings.ToLower(string(t.Workspace)), query)
	}
	threadItem := func(t conversation.Thread) chatview.SidebarEntry {
		return chatview.SidebarEntry{
			ID: t.ID, Kind: "chat", Title: t.Title,
			Pinned: t.Pinned, Archived: t.Archived, UpdatedAt: t.UpdatedAt,
			When: relativeTime(t.UpdatedAt),
			Busy: a.chat.View.Busy.Peek() && a.chat.View.Thread == t.ID,
		}
	}

	if query != "" {
		addHeader("results", locales.WbSearchResults())
		for _, t := range a.chat.Threads {
			if match(t) && (a.showArchived.Peek() || !t.Archived) {
				items = append(items, threadItem(t))
			}
		}
		return items
	}

	order := []string{}
	groups := map[string][]conversation.Thread{}
	for _, t := range a.chat.Threads {
		if t.Archived {
			continue
		}
		key := string(t.Workspace)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], t)
	}
	if len(order) == 0 {
		addHeader("empty", locales.WbNoProjects())
	}
	for _, key := range order {
		label := locales.WbNoProjects()
		if key != "" {
			label = baseName(key)
		}
		addHeader("group:"+key, label)
		threads := groups[key]
		limit := len(threads)
		if limit > 8 && !a.shellState.ExpandedGroups["more:"+key] {
			limit = 8
		}
		for _, t := range threads[:limit] {
			items = append(items, threadItem(t))
		}
		if limit < len(threads) {
			items = append(items, chatview.SidebarEntry{
				ID:    contract.ThreadID("more:" + key),
				Kind:  "more",
				Title: locales.WbMoreThreads(fmt.Sprint(len(threads) - limit)),
			})
		}
	}

	if a.showArchived.Peek() {
		var archived []conversation.Thread
		for _, t := range a.chat.Threads {
			if t.Archived {
				archived = append(archived, t)
			}
		}
		if len(archived) > 0 {
			addHeader("archived", locales.WbArchived())
			for _, t := range archived {
				items = append(items, threadItem(t))
			}
		}
	}
	return items
}

func (a *App) currentSidebarIndex(entries []chatview.SidebarEntry) int {
	path := a.router.Path()
	for i, it := range entries {
		if it.Kind == "header" {
			continue
		}
		id := string(it.ID)
		if it.Kind == "chat" {
			id = "/chat/" + id
		}
		if id == path {
			return i
		}
	}
	return -1
}

func (a *App) requestAction(kind, id string, seq int64) {
	a.pendingAction = &rowAction{kind: kind, id: id, seq: seq}
}

func (a *App) applyPending() {
	act := a.pendingAction
	if act == nil {
		return
	}
	a.pendingAction = nil
	switch act.kind {
	case "rename":
		if a.conv != nil {
			if t, err := a.conv.Thread(context.Background(), contract.ThreadID(act.id)); err == nil {
				a.RenameThread(act.id, t.Title)
			}
		}
	case "pin":
		a.SetThreadPinned(act.id, true)
	case "unpin":
		a.SetThreadPinned(act.id, false)
	case "archive":
		a.SetThreadArchived(act.id, true)
	case "restore":
		a.SetThreadArchived(act.id, false)
	case "fork":
		a.ForkThread(act.id, act.seq)
	case "export":
		a.ExportThread(act.id)
	case "delete":
		if !a.prefBool(preferences.KeyConfirmDelete, true) {
			a.DeleteThread(act.id)
			return
		}
		a.deleteID = act.id
		a.deleteOpen.Set(true)
	}
}
