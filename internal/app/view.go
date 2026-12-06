package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"poietica/internal/contract"
	"poietica/internal/features/conversation"
	"poietica/internal/features/preferences"
)

const contentWidth = 768

// view is the window's root. It mirrors Poietica's shell: a 36 DIP chrome
// bar, a 280 DIP sidebar on the chrome surface, and the main content as a
// floating white (#181818 in dark) card with a 16 DIP corner and an 8 DIP
// gap on the right and bottom.
func (a *App) view(c *ui.Context) {
	a.drainPendingChat()
	p := paletteFor(c.Theme().Dark)
	ui.Themed(c, poeticaTheme(p)).Fill().Children(func() {
		a.syncRoute()
		ui.Column(c).Fill().Background(p.Chrome).Children(func() {
			a.titleBar(c, p)
			ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
				if a.sidebarOpen {
					a.sidebar(c, p)
				}
				leftGap := float32(0)
				if !a.sidebarOpen {
					leftGap = 8
				}
				a.mainArea(c, p, leftGap)
			})
		})
		a.commandPalette(c)
		a.dialogs(c)
		a.applyPending()
	})
}

func (a *App) mainArea(c *ui.Context, p *palette, leftGap float32) {
	ui.Box(c).Grow(1).Padding(0, 8, 8, leftGap).Background(p.Chrome).Children(func() {
		ui.Box(c).Fill().Radius(16).Clip().Background(p.Ground).Children(func() {
			a.main(c)
		})
	})
}

func (a *App) syncRoute() {
	path := a.router.Path()
	if path == "/usage" {
		a.refreshUsageNew()
	}
}

func (a *App) main(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		a.router.View(c, func(r *ui.Route) {
			switch {
			case r.Match("/"):
				r.Title("新建对话")
				a.chatHome(c)
			case r.Match("/chat"):
				r.Title("新建对话")
				a.chatHome(c)
			case r.Match("/chat/{id}"):
				r.Title(a.chatTitle(r.Param("id")))
				a.chatThread(c, r.Param("id"))
			case r.Match("/threads/{id}"):
				r.Title(a.chatTitle(r.Param("id")))
				a.chatThread(c, r.Param("id"))
			case r.Match("/settings/{section...}"):
				r.Title("设置")
				if !a.renderSettingsPage(c, r.Param("section")) {
					a.settings(c, r.Param("section"))
				}
			case r.Match("/plugins"):
				r.Title("插件")
				a.integrationsNewPage(c, "plugins")
			case r.Match("/usage"):
				r.Title("用量")
				a.usageNewPage(c)
			case r.Match("/automations"):
				r.Title("自动化")
				a.automationsNewPage(c)
			case r.Match("/workspace"):
				r.Title("工作区")
				a.workspacePage(c, 0)
			case r.Match("/review"):
				r.Title("代码审查")
				a.workspacePage(c, 1)
			case r.Match("/terminal"):
				r.Title("命令运行器")
				a.workspacePage(c, 2)
			default:
				ui.Column(c).Fill().Center().Children(func() {
					ui.Text(c, "Page not found").FontSize(18).Bold()
					if ui.Button(c, "Go home").Clicked() {
						a.router.Push("/")
					}
				})
			}
		})
	})
}

// --- chrome -----------------------------------------------------------------

func (a *App) titleBar(c *ui.Context, p *palette) {
	bar := ui.Row(c).Height(36).FillWidth().Background(p.Chrome).
		Padding(0, 0, 0, 8).AlignItems(ui.Center).DragWindow()
	bar.Children(func() {
		a.pIconButton(c, "sidebar", "Toggle sidebar", 28, !a.sidebarOpen, func() {
			a.sidebarOpen = !a.sidebarOpen
		})
		ui.Spacer(c)
		a.windowButton(c, "minimize", "Minimize", false, func() {
			if a.win != nil {
				a.win.Minimize()
			}
		})
		a.windowButton(c, "maximize", "Maximize", false, func() {
			if a.win != nil {
				a.win.ToggleMaximize()
			}
		})
		a.windowButton(c, "close", "Close", true, func() {
			if a.win != nil {
				a.win.Close()
			}
		})
	})
}

func (a *App) windowButton(c *ui.Context, iconName, label string, closeButton bool, onClick func()) {
	p := paletteFor(c.Theme().Dark)
	b := ui.ButtonBase(c).Size(46, 36).Radius(0).Center().Label(label)
	color := p.Text
	switch {
	case b.Hovered() && closeButton:
		b.Background(p.CloseHover)
		color = ui.Hex("#ffffff")
	case b.Hovered():
		b.Background(p.ControlHover)
	}
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(12).TextColor(color)
	})
	b.OnClick(onClick)
}

// --- sidebar ----------------------------------------------------------------

func (a *App) sidebar(c *ui.Context, p *palette) {
	path := a.router.Path()
	if strings.HasPrefix(path, "/settings") {
		a.settingsSidebar(c, p)
		return
	}
	ui.Column(c).Width(280).FillHeight().Background(p.Chrome).Children(func() {
		ui.Column(c).Padding(8).Gap(2).Children(func() {
			a.pNavRow(c, "新建对话", "compose", path == "/chat" || path == "/", func() { a.router.Push("/chat") })
			a.pNavRow(c, "工作区", "folder", strings.HasPrefix(path, "/workspace"), func() {
				a.router.Push("/workspace")
			})
			a.pNavRow(c, "代码审查", "git", strings.HasPrefix(path, "/review"), func() {
				a.router.Push("/review")
			})
			a.pNavRow(c, "自动化", "clock", strings.HasPrefix(path, "/automations"), func() {
				a.router.Push("/automations")
			})
		})

		ui.Row(c).Padding(12, 8, 4, 8).Gap(2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "项目").FontSize(12).TextColor(p.TextMuted).Grow(1)
			a.pIconButton(c, "search", "搜索会话", 24, a.searchOpen, func() {
				a.searchOpen = !a.searchOpen
				if !a.searchOpen {
					a.search = ""
				}
			})
			a.pIconButton(c, "filter", "显示选项", 24, a.showArchived, func() {
				a.showArchived = !a.showArchived
			})
			a.pIconButton(c, "plus", "新建对话", 24, false, func() {
				a.router.Push("/chat")
			})
		})
		if a.searchOpen {
			ui.Row(c).Padding(0, 8, 6, 8).Children(func() {
				search := a.pInput(c, &a.search, "Search threads", "Search threads")
				search.Height(28).FontSize(12).Padding(0, 8)
			})
		}

		a.sidebarItems = a.buildSidebarItems()
		a.sidebarList.Key = func(i int) any { return a.sidebarItems[i].id }
		a.sidebarList.Label = func(i int) string { return a.sidebarItems[i].title }
		a.sidebarList.Header = func(i int) bool { return a.sidebarItems[i].kind == "header" }
		a.sidebarList.SelectionColor = p.SidebarAccent
		a.sidebarList.SelectionTextColor = p.Text
		if a.sidebarRoute != path {
			// Follow navigation that came from somewhere else (menu,
			// command palette, a new thread, a nav row). A click on the list
			// leaves the route alone for this frame, so its own choice
			// survives until the next one.
			a.sidebarRoute = path
			a.sidebarSelected = a.currentSidebarIndex()
		}
		items := a.sidebarItems
		list := ui.List(c, &a.sidebarList, len(items)).Grow(1).Padding(0, 8).Gap(2).
			Rows(func(row ui.ListRow) {
				it := items[row.Index]
				ct := row.Context
				pp := paletteFor(ct.Theme().Dark)
				if it.kind == "header" {
					ui.Row(ct).Height(32).Padding(0, 8).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(ct, icon("folder")).FontSize(15).TextColor(pp.TextMuted)
						ui.Text(ct, it.title).FontSize(13).TextColor(pp.Text).SingleLine().Grow(1)
					})
					return
				}
				if it.kind == "more" {
					rowEl := ui.Row(ct).Height(28).Padding(0, 8, 0, 32).AlignItems(ui.Center).
						Cursor(ui.CursorPointer)
					if rowEl.Hovered() {
						rowEl.Background(pp.SidebarAccent)
					}
					rowEl.OnClick(func() {
						a.expandedGroups[it.id] = true
					})
					rowEl.Children(func() {
						ui.Text(ct, it.title).FontSize(12).TextColor(pp.TextMuted).SingleLine()
					})
					return
				}
				color := pp.Text
				r := ui.Row(ct).Height(32).Radius(10).Padding(0, 8, 0, 32).Gap(8).
					AlignItems(ui.Center)
				if row.Hovered() && !row.Emphasized() {
					r.Background(pp.SidebarAccent)
				}
				r.Children(func() {
					ui.Text(ct, it.title).FontSize(13).SingleLine().TextColor(color).Grow(1)
					if it.kind == "chat" && a.chatView.Busy && a.chatView.Thread == contract.ThreadID(strings.TrimPrefix(it.id, "/chat/")) {
						ui.Spinner(ct).FontSize(12)
					} else if it.kind == "chat" && it.thread.Pinned {
						ui.Icon(ct, icon("pin")).FontSize(12).TextColor(pp.TextSubtle)
					}
					if it.kind == "chat" {
						tc := pp.TextSubtle
						if row.Emphasized() {
							tc = pp.Text
						}
						ui.Text(ct, relativeTime(it.thread.UpdatedAt)).FontSize(10).
							TextColor(tc).SingleLine()
					}
				})
				if it.kind == "chat" {
					r.ContextMenu(func(m *ui.Menu) {
						if m.Item("Rename…").Chosen() {
							a.requestAction("rename", strings.TrimPrefix(it.id, "/chat/"), 0)
						}
						label := "Pin"
						if it.thread.Pinned {
							label = "Unpin"
						}
						if m.Item(label).Chosen() {
							kind := "pin"
							if it.thread.Pinned {
								kind = "unpin"
							}
							a.requestAction(kind, it.id, 0)
						}
						arch := "Archive"
						if it.thread.Archived {
							arch = "Restore"
						}
						if m.Item(arch).Chosen() {
							kind := "archive"
							if it.thread.Archived {
								kind = "restore"
							}
							a.requestAction(kind, it.id, 0)
						}
						m.Separator()
						if m.Item("Export as Markdown…").Chosen() {
							a.requestAction("export", strings.TrimPrefix(it.id, "/chat/"), 0)
						}
						if m.Item("Delete…").Chosen() {
							a.requestAction("delete", strings.TrimPrefix(it.id, "/chat/"), 0)
						}
					})
				}
			})
		if list.Changed() {
			if a.sidebarSelected >= 0 && a.sidebarSelected < len(items) {
				it := items[a.sidebarSelected]
				switch it.kind {
				case "chat":
					a.OpenChat(strings.TrimPrefix(it.id, "/chat/"), true)
				case "panel":
					a.router.Push(it.id)
				case "more":
					a.expandedGroups[it.id] = true
				}
			}
		}

		ui.Row(c).FillWidth().Padding(8).Gap(4).AlignItems(ui.Center).Children(func() {
			a.usageBadge(c)
			ui.Spacer(c)
			a.pIconButton(c, "help", "帮助与关于", 28,
				strings.HasPrefix(a.router.Path(), "/settings/about"), func() {
					a.router.Push("/settings/about")
				})
			a.pIconButton(c, "settings", "设置", 28,
				strings.HasPrefix(a.router.Path(), "/settings"), func() {
					a.router.Push("/settings/general")
				})
		})
	})
}

func (a *App) buildSidebarItems() []navItem {
	var items []navItem
	addHeader := func(id, title string) {
		items = append(items, navItem{id: "header:" + id, kind: "header", title: title})
	}
	query := strings.ToLower(strings.TrimSpace(a.search))
	match := func(t conversation.Thread) bool {
		if query == "" {
			return true
		}
		return strings.Contains(strings.ToLower(t.Title), query) ||
			strings.Contains(strings.ToLower(string(t.Workspace)), query)
	}
	threadItem := func(t conversation.Thread) navItem {
		return navItem{id: "/chat/" + string(t.ID), kind: "chat", title: t.Title, thread: t}
	}

	if query != "" {
		addHeader("results", "搜索结果")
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
		addHeader("empty", "暂无项目")
	}
	for _, key := range order {
		label := "暂无项目"
		if key != "" {
			label = baseName(key)
		}
		groupID := "group:" + key
		addHeader(groupID, label)
		threads := groups[key]
		limit := len(threads)
		if limit > 8 && !a.expandedGroups["more:"+key] {
			limit = 8
		}
		for _, t := range threads[:limit] {
			items = append(items, threadItem(t))
		}
		if limit < len(threads) {
			items = append(items, navItem{
				id:    "more:" + key,
				kind:  "more",
				title: fmt.Sprintf("展开其余 %d 个会话", len(threads)-limit),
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
			addHeader("archived", "已归档")
			for _, t := range archived {
				items = append(items, threadItem(t))
			}
		}
	}
	return items
}

func (a *App) currentSidebarIndex() int {
	path := a.router.Path()
	for i, it := range a.sidebarItems {
		if it.kind == "header" {
			continue
		}
		if it.id == path {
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
		if !a.prefBool(preferences.KeyConfirmDelete, "confirm.delete", true) {
			a.DeleteThread(act.id)
			return
		}
		a.deleteID = act.id
		a.deleteOpen = true
	}
}
