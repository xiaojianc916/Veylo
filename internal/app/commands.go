package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"veylo/internal/locales"
)

// commandPalette builds the command palette and its static/plugin commands.
func (a *App) commandPalette(c *ui.Context) {
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyK) {
		a.palette.Open = true
	}
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd|ui.Alt, ui.KeyB) {
		a.sidebarOpen = !a.sidebarOpen
	}
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd|ui.Alt, ui.KeyC) {
		a.router.Push("/chat")
	}
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyE) {
		a.router.Push("/workspace")
	}
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyG) {
		a.router.Push("/review")
	}
	if !c.FocusTakesText() && (c.Shortcut(ui.Cmd, ui.KeyBackquote) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyT)) {
		a.router.Push("/terminal")
	}
	// Cmd/Ctrl+Shift+B toggles the auxiliary panel, the old shell's binding.
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyB) {
		a.toggleDock()
	}
	items := a.commandItems()
	if id, chosen := command.Palette(c, &a.palette, items); chosen {
		a.runCommand(id)
	}
}

func (a *App) commandItems() []command.Item {
	items := []command.Item{
		{ID: "new", Title: locales.WbNewChat(), Detail: locales.WbCmdNewDetail(), Keywords: "create chat", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyN}},
		{ID: "settings", Title: locales.WbSettings(), Detail: locales.WbCmdSettingsDetail(), Keywords: "preferences"},
		{ID: "providers", Title: locales.WbNavProviders(), Detail: locales.WbCmdProvidersDetail(), Keywords: "model api key openai anthropic"},
		{ID: "agent", Title: locales.WbCmdAgentTitle(), Detail: locales.WbCmdAgentDetail(), Keywords: "permissions tools context"},
		{ID: "plugins", Title: locales.WbPlugins(), Detail: locales.WbCmdPluginsDetail(), Keywords: "extensions javascript"},
		{ID: "usage", Title: locales.WbNavUsage(), Detail: locales.WbCmdUsageDetail(), Keywords: "tokens cost"},
		{ID: "proxy", Title: locales.WbNavProxy(), Detail: locales.WbCmdProxyDetail(), Keywords: "proxy reverse"},
		{ID: "automations", Title: locales.WbAutomations(), Detail: locales.WbCmdAutomationsDetail(), Keywords: "schedule cron"},
		{ID: "new-automation", Title: locales.AutoNew(), Keywords: "schedule cron"},
		{ID: "workspace", Title: locales.WbWorkspace(), Detail: locales.WbCmdWorkspaceDetail(), Keywords: "files tree project"},
		{ID: "review", Title: locales.WbReview(), Detail: locales.WbCmdReviewDetail(), Keywords: "git diff status"},
		{ID: "terminal", Title: locales.WbTerminal(), Detail: locales.WbCmdTerminalDetail(), Keywords: "shell terminal"},
		{ID: "folder", Title: locales.WbCmdOpenData(), Keywords: "storage database"},
		{ID: "plugins-folder", Title: locales.WbCmdOpenPlugins(), Keywords: "extensions folder"},
		{ID: "choose-workspace", Title: locales.WbCmdChooseWorkspace(), Keywords: "folder cwd project"},
		{ID: "toggle-dock", Title: locales.WbCmdToggleDock(), Detail: locales.WbCmdToggleDockDetail(), Keywords: "dock panel side auxiliary"},
	}
	items = append(items, a.pluginCommandItems()...)
	if a.chatThreadID != "" {
		if a.chatView.Projection.Running {
			items = append(items, command.Item{ID: "stop", Title: locales.WbCmdStop(), Keywords: "cancel abort"})
		}
		items = append(items,
			command.Item{ID: "rename", Title: locales.WbCmdRename(), Keywords: "title"},
			command.Item{ID: "export", Title: locales.WbCmdExport(), Keywords: "save file"},
		)
	}
	return items
}

func (a *App) runCommand(id string) {
	if strings.HasPrefix(id, "plugin:") {
		a.runPluginCommand(id)
		return
	}
	switch id {
	case "new":
		a.router.Push("/")
	case "settings":
		a.router.Push("/settings/general")
	case "providers":
		a.router.Push("/settings/providers")
	case "agent":
		a.router.Push("/settings/agent")
	case "plugins":
		a.router.Push("/plugins")
	case "usage":
		a.router.Push("/settings/usage")
	case "proxy":
		a.router.Push("/settings/proxy")
	case "automations":
		a.router.Push("/automations")
	case "new-automation":
		a.router.Push("/automations")
		a.openAutomationForm()
	case "workspace":
		a.router.Push("/workspace")
	case "review":
		a.router.Push("/review")
	case "terminal":
		a.router.Push("/terminal")
	case "folder":
		a.OpenDataFolder()
	case "plugins-folder":
		a.OpenPluginsFolder()
	case "choose-workspace":
		a.ChooseWorkspace()
	case "toggle-dock":
		a.toggleDock()
	case "stop":
		a.stopChat()
	case "rename":
		a.requestAction("rename", a.chatThreadID, 0)
	case "export":
		a.ExportThread(a.chatThreadID)

	}
}
