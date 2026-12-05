package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"poietica/internal/agent"
	"poietica/internal/contract"
	"poietica/internal/domain"
	"poietica/internal/features/preferences"
)

const contentWidth = 768

type timelineItem struct {
	msg  domain.Message
	live bool
	seal bool
}

// view is the window's root. It mirrors Poietica's shell: a 36 DIP chrome
// bar, a 280 DIP sidebar on the chrome surface, and the main content as a
// floating white (#181818 in dark) card with a 16 DIP corner and an 8 DIP
// gap on the right and bottom.
func (a *App) view(c *ui.Context) {
	a.drainPendingChat()
	p := paletteFor(c.Theme().Dark)
	a.md.Theme = markdownTheme(p)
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
				if a.dockVisible() && a.dock.Fullscreen {
					ui.Box(c).Grow(1).Padding(0, 8, 8, leftGap).Background(p.Chrome).Children(func() {
						ui.Box(c).Fill().Radius(16).Clip().Children(func() {
							a.rightDock(c)
						})
					})
					return
				}
				if a.dockVisible() {
					ui.Split(c, &a.dock.Width, func() {
						a.mainArea(c, p, leftGap, true)
					}, func() {
						ui.Box(c).Fill().Padding(0, 8, 8, 0).Background(p.Chrome).Children(func() {
							ui.Box(c).Fill().Radius(16).Clip().Children(func() {
								a.rightDock(c)
							})
						})
					}).SplitGap(8).SplitSecond().SplitLimits(ui.SplitLimits{
						FirstMin:  dockMainMinWidth,
						SecondMin: dockMinWidth,
						SecondMax: dockMaxWidth,
					}).Fill()
					return
				}
				if a.settingsDockVisible() {
					ui.Split(c, &a.dock.Width, func() {
						a.mainArea(c, p, leftGap, true)
					}, func() {
						ui.Box(c).Fill().Padding(0, 8, 8, 0).Background(p.Chrome).Children(func() {
							a.skillDocumentPane(c)
						})
					}).SplitGap(8).SplitSecond().SplitLimits(ui.SplitLimits{
						FirstMin:  dockMainMinWidth,
						SecondMin: dockMinWidth,
						SecondMax: dockMaxWidth,
					}).Fill()
					return
				}
				a.mainArea(c, p, leftGap, false)
			})
		})
		a.commandPalette(c)
		a.dialogs(c)
		a.applyPending()
	})
}

func (a *App) mainArea(c *ui.Context, p *palette, leftGap float32, docked bool) {
	rightGap := float32(8)
	if docked {
		// The split's 8 DIP gap already separates the two cards.
		rightGap = 0
	}
	ui.Box(c).Grow(1).Padding(0, rightGap, 8, leftGap).Background(p.Chrome).Children(func() {
		ui.Box(c).Fill().Radius(16).Clip().Background(p.Ground).Children(func() {
			a.main(c)
		})
	})
}

func (a *App) syncRoute() {
	path := a.router.Path()
	if strings.HasPrefix(path, "/threads/") {
		id := strings.TrimPrefix(path, "/threads/")
		if id != "" && id != a.threadID {
			if _, err := a.store.GetThread(id); err == nil {
				a.OpenThread(id, false)
			}
		}
	}
	if path == "/usage" && !a.usageLoaded {
		a.refreshUsage()
	}
}

func (a *App) main(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		a.router.View(c, func(r *ui.Route) {
			switch {
			case r.Match("/"):
				r.Title("新建对话")
				a.home(c)
			case r.Match("/chat"):
				r.Title("新建对话")
				a.chatHome(c)
			case r.Match("/chat/{id}"):
				r.Title(a.chatTitle(r.Param("id")))
				a.chatThread(c, r.Param("id"))
			case r.Match("/threads/{id}"):
				if a.threadID == "" {
					a.home(c)
					return
				}
				r.Title(a.thread.Title)
				a.conversation(c)
			case r.Match("/settings/{section...}"):
				r.Title("设置")
				if !a.renderSettingsPage(c, r.Param("section")) {
					a.settings(c, r.Param("section"))
				}
			case r.Match("/plugins"):
				r.Title("插件")
				a.pluginsPage(c)
			case r.Match("/plugins/panel/{plugin}/{panel}"):
				r.Title("插件面板")
				a.pluginPanel(c, r.Param("plugin"), r.Param("panel"))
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
					} else if it.kind == "thread" && a.engine.Active(it.id) {
						ui.Spinner(ct).FontSize(12)
					} else if it.kind == "thread" && it.thread.Pinned {
						ui.Icon(ct, icon("pin")).FontSize(12).TextColor(pp.TextSubtle)
					}
					if it.kind == "thread" || it.kind == "chat" {
						tc := pp.TextSubtle
						if row.Emphasized() {
							tc = pp.Text
						}
						ui.Text(ct, relativeTime(it.thread.UpdatedAt)).FontSize(10).
							TextColor(tc).SingleLine()
					}
				})
				if it.kind == "thread" {
					r.ContextMenu(func(m *ui.Menu) {
						if m.Item("Rename…").Chosen() {
							a.requestAction("rename", it.id, 0)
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
							a.requestAction("export", it.id, 0)
						}
						if m.Item("Delete…").Chosen() {
							a.requestAction("delete", it.id, 0)
						}
					})
				}
			})
		if list.Changed() {
			if a.sidebarSelected >= 0 && a.sidebarSelected < len(items) {
				it := items[a.sidebarSelected]
				switch it.kind {
				case "thread":
					a.OpenThread(strings.TrimPrefix(it.id, "/threads/"), true)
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
	match := func(t domain.Thread) bool {
		if query == "" {
			return true
		}
		return strings.Contains(strings.ToLower(t.Title), query) ||
			strings.Contains(strings.ToLower(t.Preview), query) ||
			strings.Contains(strings.ToLower(t.Workspace), query)
	}
	threadItem := func(t domain.Thread) navItem {
		return navItem{id: "/threads/" + t.ID, kind: "thread", title: t.Title, thread: t}
	}

	if query != "" {
		addHeader("results", "搜索结果")
		for _, t := range a.threads {
			if match(t) && (a.showArchived || !t.Archived) {
				items = append(items, threadItem(t))
			}
		}
		return items
	}

	if len(a.convThreads) > 0 {
		addHeader("chat", "新引擎会话")
		for _, t := range a.convThreads {
			items = append(items, navItem{
				id: "/chat/" + string(t.ID), kind: "chat", title: t.Title,
				thread: domain.Thread{Title: t.Title, UpdatedAt: t.UpdatedAt},
			})
		}
	}

	order := []string{}
	groups := map[string][]domain.Thread{}
	for _, t := range a.threads {
		if t.Archived {
			continue
		}
		key := t.Workspace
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
		var archived []domain.Thread
		for _, t := range a.threads {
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

func (a *App) home(c *ui.Context) {
	p := a.style(c)
	ui.Column(c).Fill().Background(p.Ground).Children(func() {
		ui.Spacer(c)
		ui.Column(c).WidthPercent(100).MaxWidth(contentWidth+48).Margin(0, ui.Auto).
			Padding(0, 24).Gap(10).Children(func() {
			// card and shelf are one stack: the shelf tucks behind the card's
			// bottom corners (negative margin + lower z-index, as Poietica's
			// .composer-context does with z-index: 0 under the card's 1).
			ui.Column(c).WidthPercent(100).Children(func() {
				a.composerBox(c, &a.homeDraft, 2, 10,
					"问我任何问题，输入 / 使用命令", true,
					func(k ui.TextKey) bool {
						if a.isSubmitKey(k) {
							a.homeDraft = k.Text()
							a.SendHome()
							k.SetText("")
							return true
						}
						return false
					},
					func() {
						a.pRoundIconButton(c, "plus", "添加项目或附件", a.ChooseWorkspace)
						a.pPostureChip(c, &a.homeApproval, func(m domain.ApprovalMode) {
							a.homeApproval = m
							_ = a.store.SetSetting("default_approval", string(m))
						})
						if a.homeMode == domain.ModeGoal {
							a.pChipButton(c, "目标", "sparkles", true, func() {
								a.homeMode = domain.ModeChat
							})
						}
						ui.Spacer(c)
						a.pModelChip(c, "")
						disabled := strings.TrimSpace(a.homeDraft) == "" || a.homeWorkspace == ""
						a.pSendButton(c, disabled, "up", "发送", a.SendHome)
					})
				a.metadataRow(c, a.homeWorkspace, a.homeBranch, func() {
					a.ChooseWorkspace()
				})
			})
			if a.homeWorkspace == "" {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icon("warning")).FontSize(13).TextColor(p.Warning)
					ui.Text(c, "先选择或新建一个项目，才能发送消息").FontSize(12).TextColor(p.TextMuted)
				})
			}
			if a.homeMode == domain.ModeGoal {
				a.pInput(c, &a.homeGoal, "把它当作一个持续目标，达成前不中断", "目标")
			}
		})
		ui.Spacer(c)
	})
}

// metadataRow is the project/branch shelf under the entry composer. It is the
// Poietica .composer-context: a sunken strip that tucks into the card by one
// radius (18), so the card's rounded bottom edge stays visible above it.
func (a *App) metadataRow(c *ui.Context, workspace, branch string, choose func()) {
	if workspace == "" {
		return
	}
	p := a.style(c)
	label := baseName(workspace)
	if label == "" {
		label = workspace
	}
	ui.Row(c).FillWidth().Background(p.Shelf).Radius(0, 0, 18, 18).
		Margin(-18, 0, 0, 0).ZIndex(-1).
		Padding(22, 10, 4, 10).MinHeight(58).Gap(6).
		AlignItems(ui.Center).Children(func() {
		project := ui.ButtonBase(c).Height(32).Radius(18).Padding(0, 10).Gap(6).
			AlignItems(ui.Center).Label("项目")
		if project.Hovered() {
			project.Background(p.Hover)
		}
		project.Children(func() {
			ui.Icon(c, icon("folder")).FontSize(16).TextColor(p.Text)
			ui.Text(c, label).FontSize(13).TextColor(p.Text).SingleLine()
		})
		project.OnClick(choose)
		if branch != "" {
			branchChip := ui.ButtonBase(c).Height(32).Radius(18).Padding(0, 10).Gap(6).
				AlignItems(ui.Center).Label("分支")
			if branchChip.Hovered() {
				branchChip.Background(p.Hover)
			}
			branchChip.Children(func() {
				ui.Icon(c, icon("git")).FontSize(16).TextColor(p.Text)
				ui.Text(c, branch).FontSize(13).TextColor(p.Text).SingleLine()
			})
		}
	})
}

// isSubmitKey applies the composer's send shortcut setting.
func (a *App) isSubmitKey(k ui.TextKey) bool {
	modifier, _ := a.store.GetSetting("composer.modifier_send")
	if modifier == "true" {
		return k.Key == ui.KeyEnter && (k.Mods == ui.Cmd || k.Mods == ui.Ctrl)
	}
	return k.Key == ui.KeyEnter && k.Mods == 0
}

// composerBox is Poietica's prompt-input frame (conversation-kit
// composer-frame.css): 18 DIP corners (--cp-radius), one --cp-edge hairline,
// no lift in the dark theme, a 32 DIP circular submit button and a toolbar of
// 26 DIP pills with 8/10 padding.
func (a *App) composerBox(c *ui.Context, value *string, minLines, maxLines int, placeholder string, enabled bool, onKey func(ui.TextKey) bool, toolbar func()) {
	p := a.style(c)
	card := ui.Column(c).WidthPercent(100).Background(p.Input).Radius(18).
		Border(1, p.ComposerBorder)
	// --cp-input-lift is none in the dark theme: the card is already two
	// steps above the ground and a shadow would read as a floating plate.
	if !p.Dark {
		card.Shadow(p.Lift[0].X, p.Lift[0].Y, p.Lift[0].Blur, p.Lift[0].Spread, p.Lift[0].C).
			Shadow(p.Lift[1].X, p.Lift[1].Y, p.Lift[1].Blur, p.Lift[1].Spread, p.Lift[1].C)
	}
	card.Children(func() {
		editor := ui.TextAreaBase(c, value).Lines(minLines, maxLines).
			FontSize(14).LineHeight(1.625).Padding(16, 16, 0, 16).
			Background(ui.Transparent).BorderWidth(0, 0, 0, 0).
			PlaceholderColor(p.Placeholder).
			Placeholder(placeholder).Label("Message")
		// --cp-editor-idle: 2.5 lines, 65 DIP, top aligned in the box.
		editor.MinHeight(65)
		if onKey != nil {
			editor.OnTextKey(onKey)
		}
		ui.Row(c).Padding(8, 10, 10, 10).Gap(6).AlignItems(ui.Center).Children(toolbar)
	})
}

// --- conversation -----------------------------------------------------------

func (a *App) conversation(c *ui.Context) {
	p := a.style(c)
	live, hasLive := a.engine.Snapshot(a.threadID)
	ui.Column(c).Fill().Background(p.Ground).Children(func() {
		ui.Row(c).Height(40).FillWidth().Padding(0, 24, 8, 24).Gap(6).
			AlignItems(ui.End).Children(func() {
			ui.Icon(c, icon("laptop")).FontSize(16).TextColor(p.TextMuted)
			ui.MenuButton(c, a.thread.Title, func(m *ui.Menu) {
				pinLabel := "置顶会话"
				if a.thread.Pinned {
					pinLabel = "取消置顶"
				}
				if m.Item(pinLabel).Chosen() {
					kind := "pin"
					if a.thread.Pinned {
						kind = "unpin"
					}
					a.requestAction(kind, a.thread.ID, 0)
				}
				if m.Item("重命名").Chosen() {
					a.requestAction("rename", a.thread.ID, 0)
				}
				if m.Item("分支对话").Chosen() {
					a.requestAction("fork", a.thread.ID, 0)
				}
				if m.Item("导出会话").Chosen() {
					a.requestAction("export", a.thread.ID, 0)
				}
				if m.Item("复制会话链接").Chosen() {
					mygo.Clipboard.WriteText(a.thread.ID)
				}
				m.Separator()
				arch := "归档会话"
				if a.thread.Archived {
					arch = "恢复会话"
				}
				if m.Item(arch).Chosen() {
					kind := "archive"
					if a.thread.Archived {
						kind = "restore"
					}
					a.requestAction(kind, a.thread.ID, 0)
				}
				if m.Item("删除对话…").Chosen() {
					a.requestAction("delete", a.thread.ID, 0)
				}
			}).Height(28).Radius(8).Padding(0, 6).FontSize(14).MaxWidth(420)
			ui.Spacer(c)
			label := "打开辅助面板"
			if a.dockVisible() {
				label = "收起辅助面板"
			}
			a.pIconButton(c, "panel-right", label, 28, a.dockVisible(), a.toggleDock)
		})
		if a.thread.Archived {
			ui.Row(c).Padding(4, 24, 6, 24).Gap(8).Children(func() {
				ui.Icon(c, icon("archive")).FontSize(13).TextColor(p.TextMuted)
				ui.Text(c, "这条对话已归档").FontSize(12).TextColor(p.TextMuted).Grow(1)
				ui.ButtonBase(c).Height(24).Radius(6).Padding(0, 8).Label("恢复").OnClick(func() {
					a.SetThreadArchived(a.thread.ID, false)
				}).Children(func() {
					ui.Text(c, "恢复").FontSize(12).TextColor(p.Text)
				})
			})
		}
		a.timeline(c, live, hasLive)
		a.composerDock(c, live, hasLive)
	})
}

func (a *App) timeline(c *ui.Context, live agent.Snapshot, hasLive bool) {
	p := a.style(c)
	var items []timelineItem
	for _, m := range a.messages {
		if m.Role == domain.RoleTool {
			continue
		}
		items = append(items, timelineItem{msg: m})
	}
	if live.Assistant != nil {
		items = append(items, timelineItem{msg: *live.Assistant, live: true})
	}
	if !hasLive {
		lastUser := -1
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].msg.Role == domain.RoleUser {
				lastUser = i
				break
			}
		}
		for i := lastUser + 1; i < len(items); i++ {
			if items[i].msg.Role == domain.RoleAssistant && items[i].msg.Status == domain.MessageComplete {
				items[i].seal = true
				break
			}
		}
	}
	if len(items) == 0 {
		ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
			ui.Icon(c, icon("sparkles")).FontSize(34).TextColor(p.TextSubtle)
			ui.Text(c, "How can I help?").FontSize(18).Bold().TextColor(p.Text)
			ui.Text(c, "Ask about this project, change code, or run a command.").
				FontSize(14).TextColor(p.TextMuted)
		})
		return
	}
	a.chatList.Key = func(i int) any { return items[i].msg.ID }
	a.chatList.FollowEnd = true
	a.chatList.FollowAnimation = &ui.Smooth
	list := ui.List(c, &a.chatList, len(items)).Grow(1).Padding(20, 24, 10, 24).Gap(20).Justify(ui.End)
	list.Rows(func(row ui.ListRow) {
		a.messageRow(row.Context, items[row.Index].msg, items[row.Index].live, items[row.Index].seal)
	})
	if !a.chatList.AtEnd() {
		ui.Button(c, "Jump to latest").OnClick(func() { a.chatList.ScrollToEnd() }).
			Attach(ui.AnchorBottom, ui.AnchorBottom).Bottom(10)
	}
}

func (a *App) messageRow(c *ui.Context, m domain.Message, live bool, seal bool) {
	p := a.style(c)
	switch m.Role {
	case domain.RoleUser:
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			ui.Column(c).MaxWidth(512).Padding(10, 14).
				Radius(12).Background(p.Sunken).Children(func() {
				ui.Text(c, m.Text()).FontSize(16).LineHeight(1.625).
					TextColor(p.Text).Selectable()
			})
		})
	case domain.RoleAssistant:
		ui.Column(c).WidthPercent(100).MaxWidth(contentWidth).Margin(0, ui.Auto).
			Gap(8).AlignSelf(ui.Start).Children(func() {
			if seal {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					label := "已完成"
					if a.lastTurnDuration > 0 {
						label += "，用时" + formatDuration(a.lastTurnDuration)
					}
					ui.Text(c, label).FontSize(14).TextColor(p.TextSubtle)
					ui.Icon(c, icon("chevron")).FontSize(12).TextColor(p.TextSubtle)
				})
			}
			if r := m.Reasoning(); r != "" {
				open := a.expandedReasoning[m.ID]
				row := ui.ButtonBase(c).Height(28).Padding(0, 2).Gap(6).
					AlignItems(ui.Center).Label("Thinking")
				label := "Thinking"
				if !open {
					label = firstLine(r)
					if len([]rune(label)) > 80 {
						label = string([]rune(label)[:80]) + "…"
					}
				}
				row.Children(func() {
					ui.Icon(c, icon("sparkles")).FontSize(15).TextColor(p.TextSubtle)
					ui.Text(c, label).FontSize(14).TextColor(p.TextSubtle).SingleLine()
					if open {
						ui.Text(c, "−").FontSize(12).TextColor(p.TextSubtle)
					} else {
						ui.Text(c, "+").FontSize(12).TextColor(p.TextSubtle)
					}
				})
				row.OnClick(func() { a.expandedReasoning[m.ID] = !open })
				if open {
					ui.Text(c, r).FontSize(14).LineHeight(1.5).TextColor(p.TextMuted).
						Padding(0, 0, 0, 22).Selectable()
				}
			}
			wrote := false
			calls := m.ToolCalls()
			summaryDrawn := false
			for _, part := range m.Parts {
				switch part.Kind {
				case domain.PartText:
					if strings.TrimSpace(part.Text) == "" {
						continue
					}
					wrote = true
					if live || m.Status == domain.MessageStreaming {
						markdown.Stream(c, part.Text, &a.md)
					} else {
						markdown.View(c, part.Text, &a.md)
					}
				case domain.PartToolCall:
					if part.ToolCall != nil {
						wrote = true
						if len(calls) > 1 && !summaryDrawn {
							a.toolGroupSummary(c, calls)
							summaryDrawn = true
						}
						a.toolRow(c, *part.ToolCall)
					}
				case domain.PartError:
					wrote = true
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icon("warning")).FontSize(15).TextColor(p.Danger)
						ui.Text(c, part.Text).FontSize(14).TextColor(p.Danger).Selectable().Grow(1)
					})
				}
			}
			if !wrote && (live || m.Status == domain.MessageStreaming) {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).FontSize(14)
					ui.Text(c, "Working…").FontSize(14).TextColor(p.TextMuted)
				})
			}
			if !live && m.Status != domain.MessageStreaming && strings.TrimSpace(m.Text()) != "" {
				a.messageFooter(c, m)
			}
		})
	}
}

func (a *App) messageFooter(c *ui.Context, m domain.Message) {
	p := a.style(c)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		label := relativeTime(m.CreatedAt)
		if m.Model != "" {
			label = m.Model + " · " + label
		}
		if m.Usage.Input > 0 || m.Usage.Output > 0 {
			label += fmt.Sprintf(" · %d in / %d out", m.Usage.Input, m.Usage.Output)
		}
		if m.Status == domain.MessageCancelled {
			label += " · stopped"
		}
		ui.Text(c, label).FontSize(12).TextColor(p.TextSubtle)
		a.pIconButton(c, "copy", "Copy reply", 24, false, func() {
			mygo.Clipboard.WriteText(m.Text())
		})
		a.pIconButton(c, "fork", "Fork from here", 24, false, func() {
			a.requestAction("fork", a.threadID, m.Seq)
		})
	})
}

func (a *App) toolRow(c *ui.Context, call domain.ToolCall) {
	p := a.style(c)
	open := a.expandedTools[call.ID]
	statusColor := p.TextSubtle
	switch call.Status {
	case domain.ToolDone:
		statusColor = p.Success
	case domain.ToolError, domain.ToolDenied:
		statusColor = p.Danger
	case domain.ToolWaitingApproval:
		statusColor = p.Warning
	case domain.ToolRunning:
		statusColor = p.Accent
	}
	col := ui.Column(c).WidthPercent(100).MaxWidth(608).Gap(2)
	col.Children(func() {
		row := ui.Row(c).MinHeight(32).Gap(8).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		row.OnClick(func() { a.expandedTools[call.ID] = !open })
		row.Children(func() {
			ui.Icon(c, icon(toolIconName(call.Name))).FontSize(16).TextColor(p.TextSubtle)
			ui.Text(c, toolSummaryLine(call)).FontSize(16).TextColor(p.TextMuted).SingleLine()
			ui.Spacer(c)
			if call.DurationMS > 0 {
				ui.Text(c, fmt.Sprintf("%dms", call.DurationMS)).FontSize(11).
					TextColor(p.TextSubtle)
			}
			if call.Name == "agent_task" {
				a.pIconButton(c, "message-square", "查看子代理", 22, false, func() {
					a.openSubagentTab(call.ID)
				})
			}
			ui.Text(c, toolStatusLabel(call.Status)).FontSize(11).TextColor(statusColor)
			if open {
				ui.Text(c, "−").FontSize(12).TextColor(p.TextSubtle)
			} else {
				ui.Text(c, "+").FontSize(12).TextColor(p.TextSubtle)
			}
		})
		if open {
			ui.Column(c).Background(p.Drawer).Radius(8).Padding(12).Gap(6).Children(func() {
				if args := prettyJSON(call.Arguments); args != "" {
					ui.Text(c, "Request").FontSize(11).TextColor(p.TextSubtle)
					ui.Text(c, args).Font("Consolas").FontSize(12).TextColor(p.TextMuted).
						Selectable().MaxLines(16)
				}
				if call.Result != "" && call.Status == domain.ToolDone {
					ui.Text(c, "Result").FontSize(11).TextColor(p.TextSubtle)
					ui.Text(c, call.Result).Font("Consolas").FontSize(12).TextColor(p.TextMuted).
						Selectable().MaxLines(24)
				}
				if call.Error != "" {
					ui.Text(c, call.Error).Font("Consolas").FontSize(12).
						TextColor(p.Danger).Selectable().MaxLines(10)
				}
			})
		}
	})
}

func (a *App) composerDock(c *ui.Context, live agent.Snapshot, hasLive bool) {
	p := a.style(c)
	ui.Column(c).FillWidth().Padding(6, 24, 18, 24).Gap(6).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(contentWidth).Margin(0, ui.Auto).
			Gap(6).Children(func() {
			if live.Question != nil {
				a.questionPanel(c, live.Question)
				return
			}
			if live.Pending != nil {
				a.approvalCard(c, *live.Pending)
			}
			if live.Plan != nil {
				a.planPanel(c, live.Plan)
			}
			if queued := a.engine.Queued(a.threadID); len(queued) > 0 {
				ui.Text(c, fmt.Sprintf("%d 条消息已排队", len(queued))).
					FontSize(11).TextColor(p.TextSubtle)
			}
			a.composerBox(c, &a.draft, 2, 8, "问我任何问题，输入 / 使用命令", true,
				func(k ui.TextKey) bool {
					if a.isSubmitKey(k) {
						a.draft = k.Text()
						if hasLive {
							intent := agent.IntentFollowUp
							if a.steerNext {
								intent = agent.IntentSteer
							}
							text := strings.TrimSpace(a.draft)
							if text != "" {
								_, _, _ = a.engine.SendWithIntent(a.threadID, text, intent)
								a.draft = ""
								a.drafts[a.threadID] = ""
								a.ReloadThread()
								a.ReloadThreads()
							}
						} else {
							a.SendFromComposer()
						}
						k.SetText("")
						return true
					}
					return false
				},
				func() {
					a.pRoundIconButton(c, "plus", "添加项目或附件", a.ChooseWorkspace)
					a.pPostureChip(c, &a.thread.ApprovalMode, func(m domain.ApprovalMode) {
						a.updateThread(func(t *domain.Thread) { t.ApprovalMode = m })
					})
					if a.thread.ApprovalMode == domain.ApprovalPlan {
						a.pChipButton(c, "计划", "sparkles", true, func() {
							a.updateThread(func(t *domain.Thread) { t.ApprovalMode = domain.ApprovalBuild })
						})
					}
					if a.thread.Mode == domain.ModeGoal {
						a.pChipButton(c, "目标", "sparkles", true, func() {
							a.updateThread(func(t *domain.Thread) { t.Mode = domain.ModeChat })
						})
					}
					if hasLive {
						a.pChipButton(c, "插话", "arrow", a.steerNext, func() {
							a.steerNext = !a.steerNext
						})
					}
					ui.Spacer(c)
					a.pModelChip(c, a.threadID)
					if hasLive {
						a.pSendButton(c, false, "stop", "停止", a.StopRun)
					} else {
						a.pSendButton(c, strings.TrimSpace(a.draft) == "", "up", "发送", a.SendFromComposer)
					}
				})
		})
	})
}

func (a *App) approvalCard(c *ui.Context, ap domain.Approval) {
	p := a.style(c)
	ui.Column(c).Background(p.Sunken).Radius(16).Padding(8, 12).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon("warning")).FontSize(15).TextColor(p.Warning)
			ui.Text(c, "需要授权").FontSize(13).Bold()
			ui.Text(c, ap.ToolName).FontSize(12).TextColor(p.TextMuted)
			ui.Spacer(c)
			ui.Text(c, string(ap.Safety)).FontSize(11).TextColor(p.TextSubtle)
		})
		if args := prettyJSON(ap.Arguments); args != "" {
			ui.Text(c, args).Font("Consolas").FontSize(11).TextColor(p.TextMuted).
				Selectable().MaxLines(5)
		}
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			b := ui.ButtonBase(c).Height(28).Radius(8).Padding(0, 10).Label("拒绝")
			b.Children(func() { ui.Text(c, "拒绝").FontSize(12) })
			b.OnClick(func() { a.Approve(ap.ID, false) })
			allow := ui.ButtonBase(c).Height(28).Radius(8).Padding(0, 10).Label("允许")
			allow.Background(p.Accent)
			allow.Children(func() { ui.Text(c, "允许").FontSize(12).TextColor(p.AccentText) })
			allow.OnClick(func() { a.Approve(ap.ID, true) })
		})
	})
}

// --- selector chips ---------------------------------------------------------

func (a *App) profileMenuChip(c *ui.Context, threadID string) {
	if len(a.profiles) == 0 {
		a.pMenuChip(c, "Add a provider", func(m *ui.Menu) {
			if m.Item("Providers…").Chosen() {
				a.router.Push("/settings/providers")
			}
		})
		return
	}
	currentID := a.activeProfile.ID
	if threadID != "" {
		if t, err := a.store.GetThread(threadID); err == nil && t.ProfileID != "" {
			currentID = t.ProfileID
		}
	}
	label := a.profileNameByID(currentID)
	if label == "" {
		label = "Model"
	}
	a.pMenuChip(c, label, func(m *ui.Menu) {
		for _, profile := range a.profiles {
			profile := profile
			if m.Item(profile.Name).Radio(profile.ID == currentID).Chosen() {
				if threadID != "" {
					a.updateThread(func(t *domain.Thread) { t.ProfileID = profile.ID })
				} else {
					_ = a.store.SetActiveProfile(profile.ID)
					a.ReloadProfiles()
				}
			}
		}
		m.Separator()
		if m.Item("Manage providers…").Chosen() {
			a.router.Push("/settings/providers")
		}
	})
}

func (a *App) approvalMenuChip(c *ui.Context, value *domain.ApprovalMode, set func(domain.ApprovalMode)) {
	option := postureOf(*value)
	a.pMenuChip(c, option.label, func(m *ui.Menu) {
		for _, opt := range postureOptions() {
			opt := opt
			item := m.Item(opt.label).Radio(*value == opt.mode)
			item.Subtitle(opt.detail)
			if item.Chosen() {
				*value = opt.mode
				if set != nil {
					set(opt.mode)
				}
			}
		}
	})
}

// approvalSelect keeps the settings page's control shape.
func (a *App) approvalSelect(c *ui.Context, value *domain.ApprovalMode, set func(domain.ApprovalMode)) {
	a.approvalMenuChip(c, value, set)
}

func (a *App) modeMenuChip(c *ui.Context, value *domain.ThreadMode) {
	label := "Chat"
	if *value == domain.ModeGoal {
		label = "Goal"
	}
	a.pMenuChip(c, label, func(m *ui.Menu) {
		if m.Item("Chat").Radio(*value == domain.ModeChat).Chosen() {
			*value = domain.ModeChat
		}
		if m.Item("Goal").Radio(*value == domain.ModeGoal).Chosen() {
			*value = domain.ModeGoal
		}
	})
}

func (a *App) profileNameByID(id string) string {
	for _, p := range a.profiles {
		if p.ID == id {
			return p.Name
		}
	}
	if a.activeProfile.ID != "" {
		return a.activeProfile.Name
	}
	return ""
}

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
		t, err := a.store.GetThread(act.id)
		if err == nil {
			a.RenameThread(act.id, t.Title)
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

func workspaceLabel(t domain.Thread) string {
	if t.Workspace == "" {
		return "暂无项目"
	}
	return shortPath(t.Workspace)
}

func (a *App) toolGroupSummary(c *ui.Context, calls []*domain.ToolCall) {
	p := paletteFor(c.Theme().Dark)
	var reads, searches, edits, commands, agents int
	for _, call := range calls {
		switch call.Name {
		case "read_file", "list_directory":
			reads++
		case "search_files":
			searches++
		case "write_file", "edit_file":
			edits++
		case "run_command":
			commands++
		case "agent_task":
			agents++
		}
	}
	var labels []string
	if reads > 0 {
		labels = append(labels, fmt.Sprintf("读取 %d 个文件", reads))
	}
	if searches > 0 {
		labels = append(labels, fmt.Sprintf("搜索 %d 次", searches))
	}
	if edits > 0 {
		labels = append(labels, fmt.Sprintf("编辑 %d 处", edits))
	}
	if commands > 0 {
		labels = append(labels, fmt.Sprintf("运行 %d 条命令", commands))
	}
	if agents > 0 {
		labels = append(labels, fmt.Sprintf("子代理 %d 次", agents))
	}
	if len(labels) == 0 {
		return
	}
	ui.Row(c).MinHeight(28).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icon("sparkles")).FontSize(15).TextColor(p.TextSubtle)
		ui.Text(c, strings.Join(labels, "，")).FontSize(16).TextColor(p.TextMuted)
	})
}

func toolIconName(name string) string {
	switch name {
	case "read_file", "list_directory":
		return "file"
	case "search_files":
		return "search"
	case "write_file", "edit_file":
		return "pencil"
	case "run_command":
		return "terminal"
	case "git_status", "git_diff":
		return "git"
	case "agent_task":
		return "sparkles"
	default:
		return "terminal"
	}
}

func toolSummaryLine(call domain.ToolCall) string {
	var args struct {
		Path    string `json:"path"`
		Query   string `json:"query"`
		Command string `json:"command"`
		Prompt  string `json:"prompt"`
	}
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	switch call.Name {
	case "read_file":
		return strings.TrimSpace("读取 " + args.Path)
	case "list_directory":
		return strings.TrimSpace("列出目录 " + args.Path)
	case "search_files":
		return "搜索 " + args.Query
	case "write_file", "edit_file":
		return strings.TrimSpace("编辑 " + args.Path)
	case "run_command":
		return "运行 " + args.Command
	case "git_status":
		return "Git 状态"
	case "git_diff":
		return "Git 差异 " + args.Path
	case "agent_task":
		return "子代理 " + args.Prompt
	default:
		return toolDisplayName(call.Name)
	}
}

func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d秒", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%d分%d秒", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d分", int(d.Minutes()))
}

func toolStatusLabel(s domain.ToolStatus) string {
	switch s {
	case domain.ToolRunning:
		return "运行中"
	case domain.ToolWaitingApproval:
		return "待批准"
	case domain.ToolDone:
		return "完成"
	case domain.ToolDenied:
		return "已拒绝"
	case domain.ToolError:
		return "失败"
	default:
		return "排队中"
	}
}

func toolDisplayName(name string) string {
	switch name {
	case "read_file":
		return "读取"
	case "list_directory":
		return "列出目录"
	case "search_files":
		return "搜索"
	case "write_file":
		return "写入"
	case "edit_file":
		return "编辑"
	case "run_command":
		return "运行"
	case "git_status":
		return "Git 状态"
	case "git_diff":
		return "Git 差异"
	case "agent_task":
		return "子代理"
	default:
		return name
	}
}

func prettyJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return ""
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(raw), "", "  "); err == nil {
		return buf.String()
	}
	return raw
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func humanInt(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

func shortTokens(setting string) string {
	var n int
	fmt.Sscanf(setting, "%d", &n)
	if n <= 0 {
		return "96k"
	}
	return humanInt(n)
}
