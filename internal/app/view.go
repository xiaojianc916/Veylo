package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	"veylo/internal/features/conversation"
	"veylo/internal/features/preferences"
	"veylo/internal/locales"
	"veylo/internal/ui/gallery"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/shell"
)

const contentWidth = 768

// view is the window's root. It mirrors Veylo's shell: a 36 DIP chrome
// bar, a 280 DIP sidebar on the chrome surface, and the main content as a
// floating white (#181818 in dark) card with a 16 DIP corner and an 8 DIP
// gap on the right and bottom.
func (a *App) view(c *ui.Context) {
	a.drainPendingChat()
	if a.uiTheme != nil {
		a.uiTheme.BeginResolved(c, a.chatThemeInputs(c))
		defer theme.Exit()
	}
	t := theme.T(c)
	a.syncRoute()
	ui.Column(c).Fill().Background(t.Color.Bg.Chrome).Children(func() {
		a.titleBar(c)
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			if a.sidebarOpen {
				a.sidebar(c)
			}
			leftGap := float32(0)
			if !a.sidebarOpen {
				leftGap = shell.OuterGap
			}
			a.mainArea(c, leftGap)
		})
	})
	a.commandPalette(c)
	a.dialogs(c)
	a.applyPending()
}

// mainArea lays the conversation card and, beside it, the auxiliary dock. Both
// are floating cards on the chrome ground: the same 8 DIP gap and 16 DIP
// corner, so the pair reads as one card split in two.
func (a *App) mainArea(c *ui.Context, leftGap float32) {
	if a.dockOpen() {
		if a.dockState.Fullscreen {
			a.dockCard(c, leftGap)
			return
		}
		if a.dockWidth <= 0 {
			a.dockWidth = shell.DockWidth
		}
		ui.Split(c, &a.dockWidth, func() {
			a.mainCard(c, leftGap, 0)
		}, func() {
			a.dockCard(c, 0)
		}).SplitGap(shell.OuterGap).SplitSecond().SplitLimits(ui.SplitLimits{
			FirstMin: shell.DockMainMinWidth, SecondMin: shell.DockMinWidth, SecondMax: shell.DockMaxWidth,
		}).Fill()
		return
	}
	a.mainCard(c, leftGap, shell.OuterGap)
}

// mainCard draws the floating conversation card.
func (a *App) mainCard(c *ui.Context, start, end float32) {
	t := theme.T(c)
	ui.Box(c).Grow(1).Padding(0, end, shell.OuterGap, start).
		Background(t.Color.Bg.Chrome).Children(func() {
		ui.Box(c).Fill().Radius(shell.MainRadius).Clip().Background(t.Color.Bg.Canvas).Children(func() {
			a.main(c)
		})
	})
}

// dockCard draws the auxiliary card beside the conversation.
func (a *App) dockCard(c *ui.Context, start float32) {
	t := theme.T(c)
	ui.Box(c).Fill().Padding(0, shell.OuterGap, shell.OuterGap, start).
		Background(t.Color.Bg.Chrome).Children(func() {
		ui.Box(c).Fill().Radius(shell.MainRadius).Clip().Background(t.Color.Bg.Canvas).Children(func() {
			a.dockView(c)
		})
	})
}

func (a *App) syncRoute() {
	path := a.router.Path()
	if path == "/settings/usage" {
		a.refreshUsageNew()
	}
}

func (a *App) main(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		a.router.View(c, func(r *ui.Route) {
			switch {
			case r.Match("/"):
				r.Title(locales.WbNewChat())
				a.chatHome(c)
			case r.Match("/chat"):
				r.Title(locales.WbNewChat())
				a.chatHome(c)
			case r.Match("/chat/{id}"):
				r.Title(a.chatTitle(r.Param("id")))
				a.chatThread(c, r.Param("id"))
			case r.Match("/threads/{id}"):
				r.Title(a.chatTitle(r.Param("id")))
				a.chatThread(c, r.Param("id"))
			case r.Match("/settings/{section...}"):
				r.Title(locales.WbSettings())
				if !a.renderSettingsPage(c, r.Param("section")) {
					a.settings(c, r.Param("section"))
				}
			case r.Match("/plugins"):
				r.Title(locales.WbPlugins())
				a.integrationsNewPage(c, "plugins")
			case r.Match("/automations"):
				r.Title(locales.WbAutomations())
				a.automationsNewPage(c)
			case r.Match("/workspace"):
				r.Title(locales.WbWorkspace())
				a.workspacePage(c, 0)
			case r.Match("/review"):
				r.Title(locales.WbReview())
				a.workspacePage(c, 1)
			case r.Match("/terminal"):
				r.Title(locales.WbTerminal())
				a.workspacePage(c, 2)
			case r.Match("/gallery") && mygo.IsDev():
				// The component gallery is a development route: every component
				// in every variant, appearance and text scale (plan §4.11).
				r.Title(locales.WbGallery())
				(&gallery.Gallery{Resolver: a.uiTheme}).View(c)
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

func (a *App) titleBar(c *ui.Context) {
	t := theme.T(c)
	bar := ui.Row(c).Height(shell.ChromeHeight).FillWidth().Background(t.Color.Bg.Chrome).
		Padding(0, 0, 0, shell.OuterGap).AlignItems(ui.Center).DragWindow()
	bar.Children(func() {
		shellIconButton(c, "sidebar", locales.WbToggleSidebar(), shell.IconButton, !a.sidebarOpen, func() {
			a.sidebarOpen = !a.sidebarOpen
		})
		ui.Spacer(c)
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

func (a *App) sidebar(c *ui.Context) {
	t := theme.T(c)
	path := a.router.Path()
	if strings.HasPrefix(path, "/settings") {
		a.settingsSidebar(c)
		return
	}
	ui.Column(c).Width(shell.SidebarWidth).FillHeight().Background(t.Color.Bg.Chrome).Children(func() {
		ui.Column(c).Padding(t.Space.Px8).Gap(t.Space.Px2).Children(func() {
			shellNavRow(c, locales.WbNewChat(), "compose", path == "/chat" || path == "/", func() { a.router.Push("/chat") })
			shellNavRow(c, locales.WbWorkspace(), "folder", strings.HasPrefix(path, "/workspace"), func() {
				a.router.Push("/workspace")
			})
			shellNavRow(c, locales.WbReview(), "git", strings.HasPrefix(path, "/review"), func() {
				a.router.Push("/review")
			})
			shellNavRow(c, locales.WbAutomations(), "clock", strings.HasPrefix(path, "/automations"), func() {
				a.router.Push("/automations")
			})
		})

		ui.Row(c).Padding(12, 8, 4, 8).Gap(2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.WbProjects()).FontSize(t.Text.Label.Size).TextColor(t.Color.Fg.Muted).Grow(1)
			shellIconButton(c, "search", locales.WbSearchThreads(), shell.IconButtonSmall, a.searchOpen, func() {
				a.searchOpen = !a.searchOpen
				if !a.searchOpen {
					a.search = ""
				}
			})
			shellIconButton(c, "filter", locales.WbShowOptions(), shell.IconButtonSmall, a.showArchived, func() {
				a.showArchived = !a.showArchived
			})
			shellIconButton(c, "plus", locales.WbNewChat(), shell.IconButtonSmall, false, func() {
				a.router.Push("/chat")
			})
		})
		if a.searchOpen {
			ui.Row(c).Padding(0, 8, 6, 8).Children(func() {
				search := shellInput(c, &a.search, "Search threads", "Search threads")
				search.Height(t.Size.ControlSM).FontSize(t.Text.Label.Size).Padding(0, t.Space.Px8)
			})
		}

		a.sidebarItems = a.buildSidebarItems()
		a.sidebarList.Key = func(i int) any { return a.sidebarItems[i].id }
		a.sidebarList.Label = func(i int) string { return a.sidebarItems[i].title }
		a.sidebarList.Header = func(i int) bool { return a.sidebarItems[i].kind == "header" }
		a.sidebarList.SelectionColor = t.Color.State.SelectedInactive
		a.sidebarList.SelectionTextColor = t.Color.Fg.Default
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
				ctT := theme.T(ct)
				if it.kind == "header" {
					ui.Row(ct).Height(32).Padding(0, 8).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(ct, icon("folder")).FontSize(15).TextColor(ctT.Color.Fg.Muted)
						ui.Text(ct, it.title).FontSize(13).TextColor(ctT.Color.Fg.Default).SingleLine().Grow(1)
					})
					return
				}
				if it.kind == "more" {
					rowEl := ui.Row(ct).Height(28).Padding(0, 8, 0, 32).AlignItems(ui.Center).
						Cursor(ui.CursorPointer)
					if rowEl.Hovered() {
						rowEl.Background(ctT.Color.State.SelectedInactive)
					}
					rowEl.OnClick(func() {
						a.expandedGroups[it.id] = true
					})
					rowEl.Children(func() {
						ui.Text(ct, it.title).FontSize(12).TextColor(ctT.Color.Fg.Muted).SingleLine()
					})
					return
				}
				color := ctT.Color.Fg.Default
				r := ui.Row(ct).Height(32).Radius(10).Padding(0, 8, 0, 32).Gap(8).
					AlignItems(ui.Center)
				if row.Hovered() && !row.Emphasized() {
					r.Background(ctT.Color.State.SelectedInactive)
				}
				r.Children(func() {
					ui.Text(ct, it.title).FontSize(13).SingleLine().TextColor(color).Grow(1)
					if it.kind == "chat" && a.chatView.Busy && a.chatView.Thread == contract.ThreadID(strings.TrimPrefix(it.id, "/chat/")) {
						ui.Spinner(ct).FontSize(12)
					} else if it.kind == "chat" && it.thread.Pinned {
						ui.Icon(ct, icon("pin")).FontSize(12).TextColor(ctT.Color.Fg.Subtle)
					}
					if it.kind == "chat" {
						tc := ctT.Color.Fg.Subtle
						if row.Emphasized() {
							tc = ctT.Color.Fg.Default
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
			ui.Spacer(c)
			shellIconButton(c, "help", locales.WbHelpAbout(), shell.IconButton,
				strings.HasPrefix(a.router.Path(), "/settings/about"), func() {
					a.router.Push("/settings/about")
				})
			shellIconButton(c, "settings", locales.WbSettings(), shell.IconButton,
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
				title: locales.WbMoreThreads(fmt.Sprint(len(threads) - limit)),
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
		if !a.prefBool(preferences.KeyConfirmDelete, true) {
			a.DeleteThread(act.id)
			return
		}
		a.deleteID = act.id
		a.deleteOpen = true
	}
}
