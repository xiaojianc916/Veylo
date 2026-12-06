package app

// The auxiliary dock beside the conversation card: the builders that fill each
// panel. The dock's chrome and tabs belong to workbench/shell and the panel
// list to the shell.dock.panel slot; this file only decides what a panel shows.

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	iconset "veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// loadDockPanel fills a panel on first use. The workspace panels read the same
// tree and Git status the workspace page reads, loaded once per session.
func (a *App) loadDockPanel(id string) {
	switch {
	case strings.HasPrefix(id, "workspace.dock."):
		if a.wsMod != nil && (!a.wsLoaded || a.wsView.Root == "") {
			a.wsLoaded = false
			a.ensureWorkspace()
		}
	}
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
