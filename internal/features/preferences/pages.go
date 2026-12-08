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
		m.systemPrompt.Set(value)
	}
	if value, err := setting.GetString(ctx, m.deps.Store, setting.Workspace{}, KeyMemoryNotes); err == nil {
		m.memoryNotes.Set(value)
	}
}

func (m *Module) agentPage(info PageInfo) ui.Element {
	t := theme.T()
	return m.pageFrame(info, func() {
		m.builder.Body(PageAgent)
		pattern.SettingsSection(pattern.SettingsSectionProps{
			Title: locales.PrefSystemPromptTitle(),
			Build: func() {
				pattern.SettingsBlock(func() {
					comp.TextArea(comp.TextAreaProps{
						Value: m.systemPrompt, MinHeight: t.Space.Px64 + t.Space.Px24,
						Placeholder: locales.PrefSystemPromptPlaceholder(), A11yName: locales.PrefSystemPromptLabel(),
					})
					ui.Row().Children(func() {
						comp.Button(comp.ButtonProps{Label: locales.PrefSavePrompt(), Variant: comp.Primary, Size: comp.SizeSM}).
							OnClick(func() {
								m.saveCustom(KeySystemPrompt, m.systemPrompt.Get(), locales.PrefSystemPromptSaved())
							})
					})
				})
			},
		})
		m.pageMessage()
	})
}

func (m *Module) memoryPage(info PageInfo) ui.Element {
	t := theme.T()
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
	return m.pageFrame(info, func() {
		m.builder.Body(PageMemory)
		pattern.SettingsSection(pattern.SettingsSectionProps{
			Title: locales.PrefWorkspaceInstructions(),
			Build: func() {
				pattern.SettingsRow(pattern.SettingsRowProps{
					Title: "AGENTS.md", Description: orDefault(agentsPath, locales.PrefNoWorkspace()),
					Control: func() {
						label := locales.PrefOpen()
						if !exists {
							label = locales.PrefCreate()
						}
						comp.Button(comp.ButtonProps{Label: label, Icon: icon.Folder, Variant: comp.Secondary, Size: comp.SizeSM}).
							OnClick(func() {
								if workspace == "" {
									return
								}
								if !exists {
									_ = os.MkdirAll(workspace, 0o755)
									_ = os.WriteFile(agentsPath, []byte("# Workspace instructions\n\n"), 0o644)
								}
								_ = mygo.Shell.OpenPath(agentsPath)
							})
					},
				})
			},
		})
		pattern.SettingsSection(pattern.SettingsSectionProps{
			Title: locales.PrefMemoryNotesTitle(),
			Build: func() {
				pattern.SettingsBlock(func() {
					comp.TextArea(comp.TextAreaProps{
						Value: m.memoryNotes, MinHeight: t.Space.Px64,
						Placeholder: locales.PrefMemoryPlaceholder(), A11yName: locales.PrefMemoryLabel(),
					})
					ui.Row().Children(func() {
						comp.Button(comp.ButtonProps{Label: locales.PrefSaveMemory(), Variant: comp.Primary, Size: comp.SizeSM}).
							OnClick(func() {
								m.saveCustom(KeyMemoryNotes, m.memoryNotes.Get(), locales.PrefMemorySaved())
							})
					})
				})
			},
		})
		m.pageMessage()
	})
}

func (m *Module) storagePage(info PageInfo) ui.Element {
	t := theme.T()
	return m.pageFrame(info, func() {
		rows := []struct {
			title string
			path  string
		}{
			{locales.PrefDataDir(), m.deps.DataDir},
			{locales.PrefDatabase(), filepath.Join(m.deps.DataDir, "veylo.db")},
			{locales.PrefPluginsDir(), filepath.Join(m.deps.DataDir, "plugins")},
			{locales.PrefArtifactsDir(), filepath.Join(m.deps.DataDir, "artifacts")},
		}
		pattern.SettingsSection(pattern.SettingsSectionProps{
			Title: locales.PrefStorageTitle(),
			Build: func() {
				for i, row := range rows {
					row := row
					pattern.SettingsRow(pattern.SettingsRowProps{
						Title: row.title, Description: row.path, Divider: i > 0,
						Control: func() {
							comp.Button(comp.ButtonProps{Label: locales.PrefOpen(), Icon: icon.Folder, Variant: comp.Ghost, Size: comp.SizeSM}).
								OnClick(func() { _ = mygo.Shell.OpenPath(row.path) })
						},
					})
				}
			},
		})
		comp.Text(comp.TextProps{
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

func (m *Module) pageMessage() {
	if m.pageMessageText == "" {
		return
	}
	t := theme.T()
	comp.Text(comp.TextProps{Text: m.pageMessageText, Style: t.Text.Caption, Color: t.Color.Success.Fg})
}
