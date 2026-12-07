package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	icommand "github.com/egoist/mygo/ui/command"
	"veylo/internal/locales"
	wcommand "veylo/internal/workbench/command"
)

// initCommands builds the single registry of user actions. The menu, the
// palette, plugin commands and the shortcuts all name entries here; a menu item
// projects a command instead of reimplementing it.
func (a *App) initCommands() {
	a.cmdReg = wcommand.New()
	add := func(c wcommand.Command) {
		if err := a.cmdReg.Add(c); err != nil {
			a.logger.Warn("register command", "id", c.ID, "err", err)
		}
	}
	keys := func(specID string) []string {
		for _, spec := range shortcutSpecs() {
			if spec.ID == specID {
				return []string{spec.Default}
			}
		}
		return nil
	}
	add(wcommand.Command{
		ID: "app.palette", Title: locales.WbCommandPalette(), Keywords: "commands actions",
		Keys: keys("palette"), Icon: "search",
		Run: func(context.Context, wcommand.Args) error { a.OpenPalette(); return nil },
	})
	add(wcommand.Command{
		ID: "app.new", Title: locales.WbNewChat(), Detail: locales.WbCmdNewDetail(),
		Keywords: "create chat", Keys: keys("new"), Icon: "plus",
		Run: func(context.Context, wcommand.Args) error { a.GoHome(); return nil },
	})
	add(wcommand.Command{
		ID: "app.settings", Title: locales.WbSettings(), Detail: locales.WbCmdSettingsDetail(),
		Keywords: "preferences", Keys: keys("settings"), Icon: "settings",
		Run: func(context.Context, wcommand.Args) error { a.OpenSettings(); return nil },
	})
	add(wcommand.Command{
		ID: "app.providers", Title: locales.WbNavProviders(), Detail: locales.WbCmdProvidersDetail(),
		Keywords: "model api key openai anthropic", Icon: "sparkles",
		Run: func(context.Context, wcommand.Args) error { a.router.Push("/settings/providers"); return nil },
	})
	add(wcommand.Command{
		ID: "app.agent", Title: locales.WbCmdAgentTitle(), Detail: locales.WbCmdAgentDetail(),
		Keywords: "permissions tools context", Icon: "terminal",
		Run: func(context.Context, wcommand.Args) error { a.router.Push("/settings/agent"); return nil },
	})
	add(wcommand.Command{
		ID: "app.plugins", Title: locales.WbPlugins(), Detail: locales.WbCmdPluginsDetail(),
		Keywords: "extensions javascript", Icon: "plugins",
		Run: func(context.Context, wcommand.Args) error { a.router.Push("/plugins"); return nil },
	})
	add(wcommand.Command{
		ID: "app.usage", Title: locales.WbNavUsage(), Detail: locales.WbCmdUsageDetail(),
		Keywords: "tokens cost", Icon: "chart",
		Run: func(context.Context, wcommand.Args) error { a.router.Push("/settings/usage"); return nil },
	})
	add(wcommand.Command{
		ID: "app.proxy", Title: locales.WbNavProxy(), Detail: locales.WbCmdProxyDetail(),
		Keywords: "proxy reverse", Icon: "component",
		Run: func(context.Context, wcommand.Args) error { a.router.Push("/settings/proxy"); return nil },
	})
	add(wcommand.Command{
		ID: "app.automations", Title: locales.WbAutomations(), Detail: locales.WbCmdAutomationsDetail(),
		Keywords: "schedule cron", Icon: "clock",
		Run: func(context.Context, wcommand.Args) error { a.router.Push("/automations"); return nil },
	})
	add(wcommand.Command{
		ID: "app.new-automation", Title: locales.AutoNew(), Keywords: "schedule cron", Icon: "plus",
		Run: func(context.Context, wcommand.Args) error {
			a.router.Push("/automations")
			a.openAutomationForm()
			return nil
		},
	})
	add(wcommand.Command{
		ID: "app.terminal", Title: locales.WbTerminal(), Detail: locales.WbCmdTerminalDetail(),
		Keywords: "shell terminal", Keys: keys("terminal"), Icon: "terminal",
		Run: func(context.Context, wcommand.Args) error { a.router.Push("/terminal"); return nil },
	})
	add(wcommand.Command{
		ID: "app.data-folder", Title: locales.WbCmdOpenData(), Keywords: "storage database", Icon: "folder",
		Run: func(context.Context, wcommand.Args) error { a.OpenDataFolder(); return nil },
	})
	add(wcommand.Command{
		ID: "app.plugins-folder", Title: locales.WbCmdOpenPlugins(), Keywords: "extensions folder", Icon: "folder",
		Run: func(context.Context, wcommand.Args) error { a.OpenPluginsFolder(); return nil },
	})
	add(wcommand.Command{
		ID: "app.diagnostics", Title: locales.WbCmdDiagnostics(), Detail: locales.WbCmdDiagnosticsDetail(),
		Keywords: "export logs support", Icon: "file",
		Run: func(context.Context, wcommand.Args) error { a.ExportDiagnostics(); return nil },
	})
	add(wcommand.Command{
		ID: "app.choose-workspace", Title: locales.WbCmdChooseWorkspace(), Keywords: "folder cwd project", Icon: "folder",
		Run: func(context.Context, wcommand.Args) error { a.ChooseWorkspace(); return nil },
	})
	add(wcommand.Command{
		ID: "app.toggle-dock", Title: locales.WbCmdToggleDock(), Detail: locales.WbCmdToggleDockDetail(),
		Keywords: "dock panel side auxiliary", Keys: keys("dock"), Icon: "panel-right",
		Run: func(context.Context, wcommand.Args) error { a.toggleDock(); return nil },
	})
	add(wcommand.Command{
		ID: "conversation.stop", Title: locales.WbCmdStop(), Keywords: "cancel abort",
		When: "thread.running", Icon: "stop",
		Run: func(context.Context, wcommand.Args) error { a.stopChat(); return nil },
	})
	add(wcommand.Command{
		ID: "conversation.rename", Title: locales.WbCmdRename(), Keywords: "title",
		When: "thread.active", Icon: "pencil",
		Run: func(context.Context, wcommand.Args) error {
			a.requestAction("rename", a.chatThreadID, 0)
			return nil
		},
	})
	add(wcommand.Command{
		ID: "conversation.export", Title: locales.WbCmdExport(), Keywords: "save file",
		When: "thread.active", Icon: "file",
		Run: func(context.Context, wcommand.Args) error {
			a.ExportThread(a.chatThreadID)
			return nil
		},
	})
}

// commandPalette builds the command palette from the registry plus the plugin
// commands the host contributes.
func (a *App) commandPalette(c *ui.Context) {
	for _, spec := range shortcutSpecs() {
		if a.shortcut(c, spec.ID) {
			spec.Run(a)
		}
	}
	items := a.commandItems()
	if id, chosen := icommand.Palette(c, &a.palette, items); chosen {
		a.runCommand(id)
	}
}

// commandItems is the palette's list: registry commands enabled in this
// context, then plugin commands.
func (a *App) commandItems() []icommand.Item {
	var items []icommand.Item
	if a.cmdReg != nil {
		items = append(items, a.cmdReg.PaletteItems(a.slotContext())...)
	}
	return append(items, a.pluginCommandItems()...)
}

func (a *App) runCommand(id string) {
	if strings.HasPrefix(id, "plugin:") {
		a.runPluginCommand(id)
		return
	}
	if a.cmdReg == nil {
		return
	}
	if err := a.cmdReg.Invoke(context.Background(), id, wcommand.Args{}); err != nil {
		a.logger.Warn("run command", "id", id, "err", err)
	}
}
