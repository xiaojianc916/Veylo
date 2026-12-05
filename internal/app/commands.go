package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

// commandPalette builds the command palette and its static/plugin commands.
func (a *App) commandPalette(c *ui.Context) {
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyK) {
		a.palette.Open = true
	}
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd|ui.Alt, ui.KeyB) {
		a.toggleDock()
	}
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd|ui.Alt, ui.KeyC) {
		a.openDock("chat")
	}
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyE) {
		a.openDock("files")
	}
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyG) {
		a.openDock("review")
	}
	if !c.FocusTakesText() && (c.Shortcut(ui.Cmd, ui.KeyBackquote) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyT)) {
		a.openDock("terminal")
	}
	items := a.commandItems()
	if id, chosen := command.Palette(c, &a.palette, items); chosen {
		a.runCommand(id)
	}
}

func (a *App) commandItems() []command.Item {
	items := []command.Item{
		{ID: "new", Title: "新建对话", Detail: "开始一段新对话", Keywords: "create chat", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyN}},
		{ID: "settings", Title: "设置", Detail: "通用偏好", Keywords: "preferences"},
		{ID: "providers", Title: "模型", Detail: "模型与 API Key", Keywords: "model api key openai anthropic"},
		{ID: "agent", Title: "Agent 设置", Detail: "循环、上下文与工具", Keywords: "permissions tools context"},
		{ID: "plugins", Title: "插件", Detail: "运行时扩展", Keywords: "extensions javascript"},
		{ID: "usage", Title: "用量", Detail: "Token 统计", Keywords: "tokens cost"},
		{ID: "proxy", Title: "反向代理", Detail: "WorkBuddy 账号与本地反代", Keywords: "workbuddy proxy reverse"},
		{ID: "automations", Title: "自动化", Detail: "定时任务", Keywords: "schedule cron"},
		{ID: "new-automation", Title: "新建自动化", Keywords: "schedule cron"},
		{ID: "review", Title: "代码审查", Detail: "Git 状态与差异", Keywords: "git diff status"},
		{ID: "terminal", Title: "命令运行器", Detail: "运行一条 shell 命令", Keywords: "shell terminal"},
		{ID: "toggle-dock", Title: "切换辅助面板", Detail: "右侧文件、审查、终端与辅助对话", Keywords: "right panel dock auxiliary", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Alt, Key: ui.KeyB}},
		{ID: "dock-chat", Title: "打开辅助对话", Keywords: "side chat ask", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Alt, Key: ui.KeyC}},
		{ID: "dock-files", Title: "打开文件面板", Detail: "工作区文件树", Keywords: "files tree explorer", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyE}},
		{ID: "dock-review", Title: "打开审查面板", Detail: "未提交的 git 改动", Keywords: "git diff review", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyG}},
		{ID: "dock-terminal", Title: "打开终端面板", Detail: "在工作区运行命令", Keywords: "shell command", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyT}},
		{ID: "dock-browser", Title: "打开浏览器面板", Keywords: "web page url"},
		{ID: "folder", Title: "打开数据目录", Keywords: "storage database"},
		{ID: "plugins-folder", Title: "打开插件目录", Keywords: "extensions folder"},
		{ID: "workspace", Title: "选择工作区…", Keywords: "folder cwd project"},
	}
	if a.threadID != "" {
		if a.engine.Active(a.threadID) {
			items = append(items, command.Item{ID: "stop", Title: "停止当前运行", Keywords: "cancel abort"})
		} else {
			items = append(items, command.Item{ID: "retry", Title: "重试上一轮", Keywords: "again regenerate"})
		}
		items = append(items,
			command.Item{ID: "rename", Title: "重命名当前对话…", Keywords: "title"},
			command.Item{ID: "export", Title: "导出当前对话为 Markdown…", Keywords: "save file"},
		)
	}
	for _, cmd := range a.plugins.Commands() {
		items = append(items, command.Item{
			ID:       "plugin:" + cmd.PluginID + ":" + cmd.ID,
			Title:    cmd.Title,
			Detail:   "Plugin · " + cmd.PluginName,
			Keywords: cmd.PluginName + " plugin",
		})
	}
	return items
}

func (a *App) runCommand(id string) {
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
		a.router.Push("/usage")
	case "proxy":
		a.router.Push("/settings/proxy")
	case "automations":
		a.router.Push("/automations")
	case "new-automation":
		a.router.Push("/automations")
		a.newAutomationForm()
	case "review":
		a.router.Push("/review")
	case "terminal":
		a.router.Push("/terminal")
	case "toggle-dock":
		a.toggleDock()
	case "dock-chat":
		a.openDock("chat")
	case "dock-files":
		a.openDock("files")
	case "dock-review":
		a.openDock("review")
	case "dock-terminal":
		a.openDock("terminal")
	case "dock-browser":
		a.openDock("browser")
	case "folder":
		a.OpenDataFolder()
	case "plugins-folder":
		a.OpenPluginsFolder()
	case "workspace":
		a.ChooseWorkspace()
	case "stop":
		a.StopRun()
	case "retry":
		a.RetryRun()
	case "rename":
		a.requestAction("rename", a.threadID, 0)
	case "export":
		a.ExportThread(a.threadID)
	default:
		if len(id) > 7 && id[:7] == "plugin:" {
			rest := id[7:]
			for i := 0; i < len(rest); i++ {
				if rest[i] == ':' {
					pluginID := rest[:i]
					commandID := rest[i+1:]
					out, err := a.plugins.RunCommand(pluginID, commandID)
					if err != nil {
						a.pluginError = err.Error()
						return
					}
					if out != "" {
						a.pluginMessage = out
					}
					a.invalidate()
					return
				}
			}
		}
		a.pluginError = fmt.Sprintf("unknown command %q", id)
	}
}
