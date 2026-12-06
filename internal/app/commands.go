package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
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
		{ID: "new", Title: "新建对话", Detail: "开始一段新对话", Keywords: "create chat", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyN}},
		{ID: "settings", Title: "设置", Detail: "通用偏好", Keywords: "preferences"},
		{ID: "providers", Title: "模型", Detail: "模型与 API Key", Keywords: "model api key openai anthropic"},
		{ID: "agent", Title: "Veylo 设置", Detail: "循环、上下文与工具", Keywords: "permissions tools context"},
		{ID: "plugins", Title: "插件", Detail: "运行时扩展", Keywords: "extensions javascript"},
		{ID: "usage", Title: "用量", Detail: "Token 统计", Keywords: "tokens cost"},
		{ID: "proxy", Title: "反向代理", Detail: "账号与本地反代", Keywords: "proxy reverse"},
		{ID: "automations", Title: "自动化", Detail: "定时任务", Keywords: "schedule cron"},
		{ID: "new-automation", Title: "新建自动化", Keywords: "schedule cron"},
		{ID: "workspace", Title: "工作区", Detail: "文件、预览与 Git", Keywords: "files tree project"},
		{ID: "review", Title: "代码审查", Detail: "Git 状态与差异", Keywords: "git diff status"},
		{ID: "terminal", Title: "命令运行器", Detail: "运行一条 shell 命令", Keywords: "shell terminal"},
		{ID: "folder", Title: "打开数据目录", Keywords: "storage database"},
		{ID: "plugins-folder", Title: "打开插件目录", Keywords: "extensions folder"},
		{ID: "choose-workspace", Title: "选择工作区…", Keywords: "folder cwd project"},
		{ID: "toggle-dock", Title: "切换辅助面板", Detail: "会话右侧的辅助面板", Keywords: "dock panel side auxiliary"},
	}
	if a.chatThreadID != "" {
		if a.chatView.Projection.Running {
			items = append(items, command.Item{ID: "stop", Title: "停止当前运行", Keywords: "cancel abort"})
		}
		items = append(items,
			command.Item{ID: "rename", Title: "重命名当前对话…", Keywords: "title"},
			command.Item{ID: "export", Title: "导出当前对话为 Markdown…", Keywords: "save file"},
		)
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
