package preferences

import (
	"context"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"poietica/internal/base/setting"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/pattern"
	"poietica/internal/ui/theme"
)

// loadCustom reads the values that need a text area rather than a generated
// row.
func (m *Module) loadCustom(ctx context.Context) {
	if m.deps.Store == nil {
		return
	}
	if value, err := setting.GetString(ctx, m.deps.Store, setting.Workspace{}, KeySystemPrompt); err == nil {
		m.systemPrompt = value
	}
	if value, err := setting.GetString(ctx, m.deps.Store, setting.Workspace{}, KeyMemoryNotes); err == nil {
		m.memoryNotes = value
	}
}

func (m *Module) agentPage(c *ui.Context, info PageInfo) ui.Element {
	t := theme.T(c)
	return m.pageFrame(c, info, func() {
		m.builder.Body(c, PageAgent)
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: "系统提示词",
			Build: func() {
				ui.Column(c).Padding(t.Space.Px12, t.Space.Px16).Gap(t.Space.Px8).Children(func() {
					comp.TextArea(c, comp.TextAreaProps{
						Value: &m.systemPrompt, MinHeight: t.Space.Px64 + t.Space.Px24,
						Placeholder: "追加到每个系统提示词末尾的额外指令…", A11yName: "系统提示词追加",
					})
					ui.Row(c).Gap(t.Space.Px6).Children(func() {
						if btn := comp.Button(c, comp.ButtonProps{Label: "保存提示词", Variant: comp.Primary, Size: comp.SizeSM}); btn.Clicked() {
							m.saveCustom(KeySystemPrompt, m.systemPrompt, "系统提示词已保存。")
						}
					})
				})
			},
		})
		m.pageMessage(c)
	})
}

func (m *Module) memoryPage(c *ui.Context, info PageInfo) ui.Element {
	t := theme.T(c)
	workspace := ""
	if m.deps.Workspace != nil {
		workspace = m.deps.Workspace().Root
	}
	agentsPath := ""
	exists := false
	if workspace != "" {
		agentsPath = filepath.Join(workspace, "AGENTS.md")
		if info, err := os.Stat(agentsPath); err == nil && !info.IsDir() {
			exists = true
		}
	}
	return m.pageFrame(c, info, func() {
		m.builder.Body(c, PageMemory)
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: "工作区指令",
			Build: func() {
				pattern.SettingsRow(c, pattern.SettingsRowProps{
					Title: "AGENTS.md", Description: orDefault(agentsPath, "还没有选择工作区"),
					Control: func() {
						label := "打开"
						if !exists {
							label = "创建"
						}
						if btn := comp.Button(c, comp.ButtonProps{Label: label, Icon: icon.Folder, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && workspace != "" {
							if !exists {
								_ = os.MkdirAll(workspace, 0o755)
								_ = os.WriteFile(agentsPath, []byte("# Workspace instructions\n\n"), 0o644)
							}
							_ = mygo.Shell.OpenPath(agentsPath)
						}
					},
				})
			},
		})
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: "长期记忆",
			Build: func() {
				ui.Column(c).Padding(t.Space.Px12, t.Space.Px16).Gap(t.Space.Px8).Children(func() {
					comp.TextArea(c, comp.TextAreaProps{
						Value: &m.memoryNotes, MinHeight: t.Space.Px64,
						Placeholder: "写进每个系统提示词的长期偏好…", A11yName: "长期记忆",
					})
					ui.Row(c).Gap(t.Space.Px6).Children(func() {
						if btn := comp.Button(c, comp.ButtonProps{Label: "保存记忆", Variant: comp.Primary, Size: comp.SizeSM}); btn.Clicked() {
							m.saveCustom(KeyMemoryNotes, m.memoryNotes, "记忆已保存。")
						}
					})
				})
			},
		})
		m.pageMessage(c)
	})
}

func (m *Module) storagePage(c *ui.Context, info PageInfo) ui.Element {
	t := theme.T(c)
	return m.pageFrame(c, info, func() {
		rows := []struct {
			title string
			path  string
		}{
			{"数据目录", m.deps.DataDir},
			{"数据库", filepath.Join(m.deps.DataDir, "poietica.db")},
			{"插件目录", filepath.Join(m.deps.DataDir, "plugins")},
			{"工具输出归档", filepath.Join(m.deps.DataDir, "artifacts")},
		}
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: "存储位置",
			Build: func() {
				for i, row := range rows {
					row := row
					pattern.SettingsRow(c, pattern.SettingsRowProps{
						Title: row.title, Description: row.path, Divider: i > 0,
						Control: func() {
							if btn := comp.Button(c, comp.ButtonProps{Label: "打开", Icon: icon.Folder, Variant: comp.Ghost, Size: comp.SizeSM}); btn.Clicked() {
								_ = mygo.Shell.OpenPath(row.path)
							}
						},
					})
				}
			},
		})
		comp.Text(c, comp.TextProps{
			Text:  "对话、事件、设置、用量与插件状态都写入本机同一个 SQLite 文件；没有远端账户。",
			Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
		})
	})
}

func (m *Module) saveCustom(key, value, message string) {
	if m.deps.Store == nil {
		return
	}
	if err := m.deps.Store.SetUser(context.Background(), key, value); err != nil {
		m.pageMessageText = err.Error()
		return
	}
	m.pageMessageText = message
	if m.deps.OnChanged != nil {
		m.deps.OnChanged(key)
	}
}

func (m *Module) pageMessage(c *ui.Context) {
	if m.pageMessageText == "" {
		return
	}
	t := theme.T(c)
	comp.Text(c, comp.TextProps{Text: m.pageMessageText, Style: t.Text.Caption, Color: t.Color.Success.Fg})
}
