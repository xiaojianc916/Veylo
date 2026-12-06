package app

import (
	"context"
	"fmt"
	"strings"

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

const contentWidth = 768

// view is the window's root: the shell draws the frame and every region comes
// from a slot. The app only drains queued UI work before the frame and applies
// deferred navigation after it.
func (a *App) view(c *ui.Context) {
	a.drainPendingChat()
	a.syncRoute()
	a.syncShellState()
	if a.frame != nil {
		a.frame.View(c)
	}
	// The shell's own buttons (close, full screen) write the state; take them
	// back so the wanted flag does not reopen a dock the user just closed.
	if a.onChatRoute() && a.shellState != nil {
		a.dockWanted = a.shellState.DockOpen
	}
	a.applyPending()
}

// syncRoute refreshes the module surfaces that are only needed on one route.
func (a *App) syncRoute() {
	if a.router.Path() == "/settings/usage" {
		a.refreshUsageNew()
	}
}

// --- chrome ---

// windowControls draws minimize, maximize and close at the right of the title
// bar. The shell owns the bar; the app supplies the controls.
func (a *App) windowControls(c *ui.Context) {
	a.windowButton(c, "minimize", locales.WbMinimize(), false, func() {
		if a.win != nil {
			a.win.Minimize()
		}
	})
	a.windowButton(c, "maximize", locales.WbMaximize(), false, func() {
		if a.win != nil {
			a.win.ToggleMaximize()
		}
	})
	a.windowButton(c, "close", locales.WbClose(), true, func() {
		if a.win != nil {
			a.win.Close()
		}
	})
}

func (a *App) windowButton(c *ui.Context, iconName, label string, closeButton bool, onClick func()) {
	t := theme.T(c)
	b := ui.ButtonBase(c).Size(shell.ChromeButtonWidth, shell.ChromeHeight).Radius(0).Center().Label(label)
	color := t.Color.Fg.Default
	switch {
	case b.Hovered() && closeButton:
		b.Background(t.Color.CloseHover)
		color = ui.Hex("#ffffff")
	case b.Hovered():
		b.Background(t.Color.State.Hover)
	}
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(12).TextColor(color)
	})
	b.OnClick(onClick)
}

// --- sidebar ----------------------------------------------------------------

func (a *App) sidebarModel() *chatview.Sidebar {
	path := a.router.Path()
	entries := a.buildSidebarEntries()
	if a.sidebarRoute != path {
		// Follow navigation that came from somewhere else (menu, command
		// palette, a new thread, a nav row). A click on the list leaves the
		// route alone for this frame, so its own choice survives until the
		// next one.
		a.sidebarRoute = path
		a.sidebarSelected = a.currentSidebarIndex(entries)
	}
	return &chatview.Sidebar{
		Nav: []chatview.SidebarNav{
			{Label: locales.WbNewChat(), Icon: iconset.Compose, Active: path == "/chat" || path == "/", OnClick: func() { a.router.Push("/chat") }},
			{Label: locales.WbWorkspace(), Icon: iconset.Folder, Active: strings.HasPrefix(path, "/workspace"), OnClick: func() { a.router.Push("/workspace") }},
			{Label: locales.WbReview(), Icon: iconset.Git, Active: strings.HasPrefix(path, "/review"), OnClick: func() { a.router.Push("/review") }},
			{Label: locales.WbAutomations(), Icon: iconset.Clock, Active: strings.HasPrefix(path, "/automations"), OnClick: func() { a.router.Push("/automations") }},
		},
		Projects: locales.WbProjects(), SearchHint: "Search threads",
		SearchLabel: locales.WbSearchThreads(), FilterLabel: locales.WbShowOptions(), NewLabel: locales.WbNewChat(),
		Entries: entries, List: &a.sidebarList, Selected: &a.sidebarSelected,
		Search: &a.search, SearchOpen: a.searchOpen, ShowArchived: a.showArchived,
		OnSearch: func() {
			a.searchOpen = !a.searchOpen
			if !a.searchOpen {
				a.search = ""
			}
		},
		OnFilter:     func() { a.showArchived = !a.showArchived },
		OnNew:        func() { a.router.Push("/chat") },
		OnOpenThread: func(id contract.ThreadID) { a.OpenChat(string(id), true) },
		OnMore:       func(id contract.ThreadID) { a.expandedGroups["more:"+strings.TrimPrefix(string(id), "more:")] = true },
		OnAction:     func(kind string, id contract.ThreadID) { a.requestAction(kind, string(id), 0) },
	}
}

// sideChatModel builds the dock's side-chat pane from the open thread.
func (a *App) sideChatModel() *chatview.SideChat {
	var lines []chatview.SideChatLine
	msgs := a.chatView.Projection.Messages
	shown := 0
	for i := len(msgs) - 1; i >= 0 && shown < 4; i-- {
		text := messagePlain(msgs[i].Parts)
		if strings.TrimSpace(text) == "" {
			continue
		}
		shown++
		role := locales.ConvDockYou()
		if msgs[i].Role == core.RoleAssistant {
			role = a.chatView.ModelName
			if role == "" {
				role = locales.ConvDockAssistant()
			}
		}
		lines = append([]chatview.SideChatLine{{Role: role, Text: text}}, lines...)
	}
	return &chatview.SideChat{
		Lines: lines, Draft: &a.dockAsk, Running: a.chatView.Busy,
		OnSend: func(text string) { a.sendChat(text) }, OnAttach: a.ChooseWorkspace,
	}
}

// messagePlain flattens a message's text parts.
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
	query := strings.ToLower(strings.TrimSpace(a.search))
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
			Busy: a.chatView.Busy && a.chatView.Thread == t.ID,
		}
	}

	if query != "" {
		addHeader("results", locales.WbSearchResults())
		for _, t := range a.convThreads {
			if match(t) && (a.showArchived || !t.Archived) {
				items = append(items, threadItem(t))
			}
		}
		return items
	}

	order := []string{}
	groups := map[string][]conversation.Thread{}
	for _, t := range a.convThreads {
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
		if limit > 8 && !a.expandedGroups["more:"+key] {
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

	if a.showArchived {
		var archived []conversation.Thread
		for _, t := range a.convThreads {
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

// --- home -------------------------------------------------------------------

// --- pending actions --------------------------------------------------------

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
		a.deleteOpen = true
	}
}
