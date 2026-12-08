package app

// The auxiliary dock beside the conversation card: the builders that fill each
// panel. The dock's chrome and tabs belong to workbench/shell and the panel
// list to the shell.dock.panel slot; this file only decides what a panel shows.

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
		if a.wsMod != nil && (!a.ws.Loaded || a.ws.View.Root.Peek() == "") {
			a.ws.Loaded = false
			a.ensureWorkspace()
		}
	}
}

// dockBrowser opens a page in a web view: the address bar above, the page
// below. The view itself is made by the window, because a page needs one.
func (a *App) dockBrowser() {
	t := theme.T()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(t.Space.Px12), s.Gap(t.Space.Px8)).Children(func() {
		ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(func() {
			field := ui.TextInputBase(a.dockURL).Placeholder(locales.ConvDockBrowserPlaceholder())
			field.Element = field.Element.Style(
				s.Height(t.Size.ControlMD), s.Grow(1), s.Padding(0, t.Space.Px8),
				s.FontSize(t.Text.Body.Size), s.Radius(t.Radius.Control),
				s.Background(t.Color.Bg.Input),
				s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default),
				s.PlaceholderColor(t.Color.Fg.Subtle),
			).Label(locales.ConvDockBrowser())
			field.OnSubmit(func() { a.openDockBrowser(a.dockURL.Get()) })
			comp.Button(comp.ButtonProps{Label: locales.ConvDockGo(), Size: comp.SizeSM, Variant: comp.Secondary}).
				OnClick(func() { a.openDockBrowser(a.dockURL.Get()) })
		})
		if a.dockPage != nil {
			ui.WebView(a.dockPage).Style(s.Grow(1), s.Radius(t.Radius.Card), s.Overflow(s.Clip))
			return
		}
		pattern.EmptyState(pattern.EmptyStateProps{
			Icon: iconset.Globe, Title: locales.ConvDockBrowser(), Description: locales.ConvDockBrowserPlaceholder(),
		})
	})
}

// openDockBrowser loads a URL in the dock's web view, creating the view on
// first use. Anything without a scheme gets https.
func (a *App) openDockBrowser(raw string) {
	url := strings.TrimSpace(raw)
	if url == "" {
		return
	}
	if !strings.Contains(url, "://") {
		url = "https://" + url
	}
	a.dockURL.Set(url)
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
