package app

// The auxiliary dock beside the conversation card: its state, the panels it
// offers and the builders that fill them. The look lives in workbench/dock;
// this file only decides what each panel shows.

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	iconset "veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/dock"
)

// dockOpen reports whether the auxiliary card shows. It belongs to the
// conversation surface: no conversation, no dock.
func (a *App) dockOpen() bool {
	if !a.dockState.Open {
		return false
	}
	path := a.router.Path()
	return strings.HasPrefix(path, "/chat") || strings.HasPrefix(path, "/threads/")
}

// openDockPanel opens a panel as a tab and focuses it.
func (a *App) openDockPanel(kind dock.Kind) {
	known := false
	for _, tab := range a.dockState.Tabs {
		if tab == kind {
			known = true
			break
		}
	}
	if !known {
		a.dockState.Tabs = append(a.dockState.Tabs, kind)
	}
	a.dockState.Active = kind
	a.dockState.MenuOpen = false
	a.dockState.Open = true
	a.loadDockPanel(kind)
}

// closeDockPanel drops one tab and moves the selection to a neighbour.
func (a *App) closeDockPanel(kind dock.Kind) {
	tabs := make([]dock.Kind, 0, len(a.dockState.Tabs))
	for _, tab := range a.dockState.Tabs {
		if tab != kind {
			tabs = append(tabs, tab)
		}
	}
	a.dockState.Tabs = tabs
	if a.dockState.Active == kind {
		a.dockState.Active = ""
		if len(tabs) > 0 {
			a.dockState.Active = tabs[len(tabs)-1]
		}
	}
	if len(tabs) == 0 {
		a.dockState.Open = false
	}
}

// loadDockPanel fills a panel on first use. The workspace panels read the
// same tree and Git status the workspace page reads, loaded once per session.
func (a *App) loadDockPanel(kind dock.Kind) {
	switch kind {
	case dock.KindFiles, dock.KindReview:
		if a.wsMod != nil && (!a.wsLoaded || a.wsView.Root == "") {
			a.wsLoaded = false
			a.ensureWorkspace()
		}
	}
}

// dockView draws the dock card content. The state is passed by pointer: a
// copy would let a click made while the frame builds (opening a panel) be
// overwritten by the copy at the end of the frame, which is exactly how the
// launcher once looked dead.
func (a *App) dockView(c *ui.Context) {
	s := &a.dockState
	s.OnOpen = a.openDockPanel
	s.OnSelect = func(kind dock.Kind) {
		a.dockState.Active = kind
		a.loadDockPanel(kind)
	}
	s.OnClose = a.closeDockPanel
	s.OnToggleFullscreen = func() { a.dockState.Fullscreen = !a.dockState.Fullscreen }
	s.OnClosePanel = func() {
		a.dockState.Open = false
		a.dockState.Fullscreen = false
	}
	m := &dock.Model{State: s, Panels: a.dockPanels()}
	m.View(c)
}

// dockPanels maps every built-in panel onto its builder, in the old dock's
// order: the side chat first, then files, review, terminal and the browser.
func (a *App) dockPanels() []dock.Panel {
	panels := []dock.Panel{
		{Kind: dock.KindSideChat, Title: locales.ConvDockAuxChat(), Icon: iconset.MessageSquare, Offer: true,
			Build: func(c *ui.Context) { a.dockSideChat(c) }},
		{Kind: dock.KindFiles, Title: locales.ConvDockFiles(), Icon: iconset.Folder, Offer: true,
			Build: func(c *ui.Context) { a.dockFiles(c) }},
		{Kind: dock.KindReview, Title: locales.ConvDockReview(), Icon: iconset.GitDiff, Offer: true,
			Build: func(c *ui.Context) { a.dockReview(c) }},
		{Kind: dock.KindTerminal, Title: locales.ConvDockTerminal(), Icon: iconset.Terminal, Offer: true,
			Build: func(c *ui.Context) { a.dockTerminal(c) }},
		{Kind: dock.KindBrowser, Title: locales.ConvDockBrowser(), Icon: iconset.Globe, Offer: true,
			Build: func(c *ui.Context) { a.dockBrowser(c) }},
	}
	return append(panels, a.pluginPanels()...)
}

// dockSideChat is the side question: a short read of this thread's last
// exchange and one pill composer pinned at the bottom.
func (a *App) dockSideChat(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Children(func() {
		feed := ui.Scroll(c).Grow(1)
		feed.Children(func() {
			ui.Column(c).Padding(t.Space.Px16).Gap(t.Space.Px12).Children(func() {
				comp.Text(c, comp.TextProps{
					Text: locales.ConvDockAuxHint(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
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
					ui.Column(c).FillWidth().Gap(t.Space.Px2).Children(func() {
						comp.Text(c, comp.TextProps{Text: role, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
						comp.Text(c, comp.TextProps{
							Text: text, Style: t.Text.Body, Color: t.Color.Fg.Default, MaxLines: 8,
						})
					})
				}
			})
		})
		ui.Row(c).FillWidth().Padding(t.Space.Px8).Children(func() {
			pill := ui.Row(c).FillWidth().Height(44).Radius(t.Radius.Pill).
				Padding(t.Space.Px6, t.Space.Px8).Gap(t.Space.Px6).AlignItems(ui.Center).
				Background(t.Color.Bg.Input).Border(t.Border.Default, t.Color.Fg.Default.Alpha(0.09))
			pill.Children(func() {
				comp.PromptRoundButton(c, comp.PromptRoundButtonProps{
					Icon: iconset.Plus, A11yName: locales.ConvAddAttachment(), OnClick: a.ChooseWorkspace,
				})
				field := ui.TextInputBase(c, &a.dockAsk).Height(30).Grow(1).
					FontSize(t.Text.Body.Size).Background(ui.Transparent).BorderWidth(0).
					Placeholder(locales.ConvDockAuxPlaceholder()).
					PlaceholderColor(t.Color.Fg.Subtle).Label(locales.ConvDockAuxChat())
				field.OnSubmit(func() { a.sendDockAsk() })
				comp.PromptSend(c, comp.PromptSendProps{
					Disabled: strings.TrimSpace(a.dockAsk) == "", A11yName: locales.ConvSend(),
					OnClick: func() { a.sendDockAsk() },
				})
			})
		})
	})
}

// sendDockAsk posts the side question into the open conversation.
func (a *App) sendDockAsk() {
	text := strings.TrimSpace(a.dockAsk)
	if text == "" {
		return
	}
	a.dockAsk = ""
	a.sendChat(text)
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

// dockFiles draws the workspace tree, its selected preview and the branch.
func (a *App) dockFiles(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Padding(t.Space.Px12).Gap(t.Space.Px8).Children(func() {
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			comp.Icon(c, comp.IconProps{Name: iconset.Folder, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
			name := baseName(a.wsView.Root)
			if name == "" {
				name = locales.WbDockNoWorkspace()
			}
			comp.Text(c, comp.TextProps{Text: name, Style: t.Text.Label, Color: t.Color.Fg.Default}).Grow(1).MaxLines(1)
			if a.wsView.Branch != "" {
				comp.Badge(c, comp.BadgeProps{Label: a.wsView.Branch, Tone: comp.RoleNeutral})
			}
			if refresh := comp.IconButton(c, comp.IconButtonProps{
				Icon: iconset.Refresh, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.ConvDockRefresh(),
			}); refresh.Clicked() {
				a.refreshWorkspace()
			}
		})
		if a.wsView.Root == "" {
			pattern.EmptyState(c, pattern.EmptyStateProps{
				Icon: iconset.Folder, Title: locales.WbDockNoWorkspace(), Description: locales.ConvDockPickProject(),
			})
			return
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(t.Space.Px0).Children(func() {
				a.dockTreeRows(c, "", 0)
			})
		})
		if a.wsView.Preview.Path != "" && a.wsPreviewText != "" {
			pattern.CodeBlock(c, pattern.CodeBlockProps{
				Code: a.wsPreviewText, ShowLineNumbers: true, CollapseAfter: 12,
			})
		}
	})
}

// dockTreeRows renders one loaded directory, indented by depth.
func (a *App) dockTreeRows(c *ui.Context, dir string, depth int) {
	t := theme.T(c)
	key := dir
	if key == "" {
		key = "."
	}
	for _, entry := range a.wsView.Entries[key] {
		entry := entry
		indent := float32(depth) * 14
		row := ui.ButtonBase(c).Height(26).PaddingStart(t.Space.Px6 + indent).PaddingEnd(t.Space.Px6).
			Gap(t.Space.Px4).Radius(t.Space.Px4).AlignItems(ui.Center).Label(entry.Name)
		if a.wsView.Selected == entry.Path {
			row.Background(t.Color.Accent.Subtle)
		} else if row.Hovered() {
			row.Background(t.Color.State.Hover)
		}
		row.Children(func() {
			name := iconset.File
			if entry.Dir {
				name = iconset.Folder
				if a.wsView.Expanded[entry.Path] {
					name = iconset.Chevron
				}
			}
			comp.Icon(c, comp.IconProps{Name: name, Size: t.Size.IconSM})
			comp.Text(c, comp.TextProps{Text: entry.Name, Style: t.Text.Body, Color: t.Color.Fg.Default}).Grow(1).MaxLines(1)
		})
		if row.Clicked() {
			if entry.Dir {
				a.toggleWorkspaceDir(entry.Path)
			} else {
				a.selectWorkspaceFile(entry.Path)
			}
		}
		if entry.Dir && a.wsView.Expanded[entry.Path] {
			a.dockTreeRows(c, entry.Path, depth+1)
		}
	}
}

// dockReview lists the changed files over the selected diff.
func (a *App) dockReview(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Padding(t.Space.Px12).Gap(t.Space.Px8).Children(func() {
		label := locales.ConvDockChanged()
		if !a.wsView.IsGit {
			label = locales.ConvDockNotGit()
		}
		comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Label, Color: t.Color.Fg.Muted})
		if len(a.wsView.ReviewFiles) == 0 {
			comp.Text(c, comp.TextProps{
				Text: locales.ConvDockNoChanges(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
			})
			return
		}
		ui.Column(c).Gap(t.Space.Px2).Children(func() {
			for i, file := range a.wsView.ReviewFiles {
				index, changed := i, file
				row := ui.ButtonBase(c).Height(28).Padding(0, t.Space.Px6).Gap(t.Space.Px6).
					Radius(t.Space.Px4).AlignItems(ui.Center).Label(changed.Path)
				if a.wsView.ReviewSelected == index {
					row.Background(t.Color.Accent.Subtle)
				}
				row.Children(func() {
					comp.Badge(c, comp.BadgeProps{Label: strings.TrimSpace(changed.Code), Tone: reviewTone(changed.Code)})
					comp.Text(c, comp.TextProps{
						Text: changed.Path, Style: t.Text.Caption, Color: t.Color.Fg.Default,
					}).Grow(1).MaxLines(1)
				})
				if row.Clicked() {
					a.selectReviewFile(index)
				}
			}
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Children(func() {
				if a.wsView.Diff == "" {
					comp.Text(c, comp.TextProps{
						Text: locales.ConvDockPickDiff(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
					})
					return
				}
				pattern.DiffView(c, pattern.DiffViewProps{Diff: a.wsView.Diff, ShowLineNumbers: true})
			})
		})
	})
}

// dockTerminal runs one command in the workspace and reads its output.
func (a *App) dockTerminal(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Padding(t.Space.Px12).Gap(t.Space.Px8).Children(func() {
		if strings.TrimSpace(a.wsTerminalText) == "" {
			pattern.EmptyState(c, pattern.EmptyStateProps{
				Icon: iconset.Terminal, Title: locales.ConvDockTerminal(), Description: locales.ConvDockTerminalDetail(),
			})
		} else {
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).Children(func() {
					pattern.TerminalView(c, pattern.TerminalProps{Output: a.wsTerminalText, Wrap: true})
				})
			})
		}
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			field := comp.Input(c, comp.InputProps{
				Value: &a.wsCommand, Placeholder: locales.ConvDockCommandPlaceholder(),
				A11yName: locales.ConvDockTerminal(),
			})
			_ = field
			if a.wsRunning {
				comp.Spinner(c, comp.SpinnerProps{})
				return
			}
			run := comp.Button(c, comp.ButtonProps{
				Label: locales.ConvDockRun(), Icon: iconset.Play, Variant: comp.Primary,
				Size: comp.SizeSM, Disabled: !a.wsView.Trusted,
			})
			if run.Clicked() {
				a.runWorkspaceCommand(strings.TrimSpace(a.wsCommand))
			}
			clear := comp.Button(c, comp.ButtonProps{
				Label: locales.DsClear(), Icon: iconset.Close, Variant: comp.Ghost, Size: comp.SizeSM,
			})
			if clear.Clicked() {
				a.wsTerminalText = ""
			}
		})
	})
}

// dockBrowser opens a page in a web view: the address bar above, the page
// below. The view itself is made by the window, because a page needs one.
func (a *App) dockBrowser(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Padding(t.Space.Px12).Gap(t.Space.Px8).Children(func() {
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			field := ui.TextInputBase(c, &a.dockURL).Height(t.Size.ControlMD).Grow(1).
				Padding(0, t.Space.Px8).FontSize(t.Text.Body.Size).Radius(t.Radius.Control).
				Background(t.Color.Bg.Input).Border(t.Border.Default, t.Color.Border.Default).
				Placeholder(locales.ConvDockBrowserPlaceholder()).
				PlaceholderColor(t.Color.Fg.Subtle).Label(locales.ConvDockBrowser())
			if field.Focused() {
				field.Border(t.Border.Default, t.Color.Border.Focus)
			}
			field.OnSubmit(func() { a.openDockBrowser(a.dockURL) })
			if open := comp.Button(c, comp.ButtonProps{Label: locales.ConvDockGo(), Size: comp.SizeSM, Variant: comp.Secondary}); open.Clicked() {
				a.openDockBrowser(a.dockURL)
			}
		})
		if a.dockPage != nil {
			ui.WebView(c, a.dockPage).Grow(1).Radius(t.Radius.Card).Clip()
			return
		}
		pattern.EmptyState(c, pattern.EmptyStateProps{
			Icon: iconset.Globe, Title: locales.ConvDockBrowser(), Description: locales.ConvDockBrowserPlaceholder(),
		})
	})
}

// openDockBrowser loads a URL in the dock's web view, making the view the
// first time. Anything without a scheme gets https, because a page of the
// app's own frontend is not what the address bar means here.
func (a *App) openDockBrowser(raw string) {
	url := strings.TrimSpace(raw)
	if url == "" {
		return
	}
	if !strings.Contains(url, "://") {
		url = "https://" + url
	}
	a.dockURL = url
	if a.dockPage == nil {
		if a.win == nil {
			return
		}
		page, err := a.win.NewWebView(mygo.WebViewOptions{URL: url})
		if err != nil {
			a.logger.Warn("open dock browser", "err", err)
			return
		}
		a.dockPage = page
		return
	}
	if err := a.dockPage.Page().LoadURL(url); err != nil {
		a.logger.Warn("dock browser load", "err", err)
	}
}

// reviewTone colors a changed file's status code.
func reviewTone(code string) comp.Role {
	switch {
	case strings.Contains(code, "?"), strings.Contains(code, "A"):
		return comp.RoleSuccess
	case strings.Contains(code, "D"):
		return comp.RoleDanger
	}
	return comp.RoleWarning
}
