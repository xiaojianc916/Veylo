package preferences

import (
	"context"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"veylo/internal/base/setting"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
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
			Title: locales.PrefSystemPromptTitle(),
			Build: func() {
				pattern.SettingsBlock(c, func() {
					comp.TextArea(c, comp.TextAreaProps{
						Value: &m.systemPrompt, MinHeight: t.Space.Px64 + t.Space.Px24,
						Placeholder: locales.PrefSystemPromptPlaceholder(), A11yName: locales.PrefSystemPromptLabel(),
					})
					ui.Row(c).Children(func() {
						if btn := comp.Button(c, comp.ButtonProps{Label: locales.PrefSavePrompt(), Variant: comp.Primary, Size: comp.SizeSM}); btn.Clicked() {
							m.saveCustom(KeySystemPrompt, m.systemPrompt, locales.PrefSystemPromptSaved())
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
		if stat, err := os.Stat(agentsPath); err == nil && !stat.IsDir() {
			exists = true
		}
	}
	return m.pageFrame(c, info, func() {
		m.builder.Body(c, PageMemory)
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: locales.PrefWorkspaceInstructions(),
			Build: func() {
				pattern.SettingsRow(c, pattern.SettingsRowProps{
					Title: "AGENTS.md", Description: orDefault(agentsPath, locales.PrefNoWorkspace()),
					Control: func() {
						label := locales.PrefOpen()
						if !exists {
							label = locales.PrefCreate()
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
			Title: locales.PrefMemoryNotesTitle(),
			Build: func() {
				pattern.SettingsBlock(c, func() {
					comp.TextArea(c, comp.TextAreaProps{
						Value: &m.memoryNotes, MinHeight: t.Space.Px64,
						Placeholder: locales.PrefMemoryPlaceholder(), A11yName: locales.PrefMemoryLabel(),
					})
					ui.Row(c).Children(func() {
						if btn := comp.Button(c, comp.ButtonProps{Label: locales.PrefSaveMemory(), Variant: comp.Primary, Size: comp.SizeSM}); btn.Clicked() {
							m.saveCustom(KeyMemoryNotes, m.memoryNotes, locales.PrefMemorySaved())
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
			{locales.PrefDataDir(), m.deps.DataDir},
			{locales.PrefDatabase(), filepath.Join(m.deps.DataDir, "veylo.db")},
			{locales.PrefPluginsDir(), filepath.Join(m.deps.DataDir, "plugins")},
			{locales.PrefArtifactsDir(), filepath.Join(m.deps.DataDir, "artifacts")},
		}
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: locales.PrefStorageTitle(),
			Build: func() {
				for i, row := range rows {
					row := row
					pattern.SettingsRow(c, pattern.SettingsRowProps{
						Title: row.title, Description: row.path, Divider: i > 0,
						Control: func() {
							if btn := comp.Button(c, comp.ButtonProps{Label: locales.PrefOpen(), Icon: icon.Folder, Variant: comp.Ghost, Size: comp.SizeSM}); btn.Clicked() {
								_ = mygo.Shell.OpenPath(row.path)
							}
						},
					})
				}
			},
		})
		comp.Text(c, comp.TextProps{
			Text:  locales.PrefStorageNote(),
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
