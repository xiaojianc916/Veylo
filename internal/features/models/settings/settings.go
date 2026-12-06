// Package settings renders the model profiles and role mapping pages. It is
// part of features/models so the pages use the module's own types and never
// reach into the legacy store.
package settings

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"

	"poietica/internal/features/models"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/pattern"
	"poietica/internal/ui/theme"
)

// Form is the profile editor's state.
type Form struct {
	ID            string
	Name          string
	Family        string
	BaseURL       string
	Model         string
	APIKey        string
	ContextWindow string
	MaxOutput     string
	Temperature   string
}

// Model is the settings view state.
type Model struct {
	Profiles []models.Profile
	ActiveID string
	Roles    map[models.Role]string

	FormOpen bool
	Form     Form
	Error    string
	Message  string

	OnNew     func()
	OnEdit    func(id string)
	OnDelete  func(id string)
	OnSetMain func(id string)
	OnSetRole func(role models.Role, id string)
	OnSave    func(form Form)
	OnCancel  func()
	OnDismiss func()
}

// Handles reports whether section is a models settings page.
func Handles(section string) bool { return section == "providers" || section == "roles" }

// Page renders the providers or roles page.
func (m *Model) Page(c *ui.Context, section string) {
	switch section {
	case "roles":
		m.rolesPage(c)
	default:
		m.providersPage(c)
	}
}

func (m *Model) providersPage(c *ui.Context) {
	m.page(c, "模型", "配置模型端点与 API Key；密钥只进本机钥匙串，数据库只存引用。", func() {
		if btn := comp.Button(c, comp.ButtonProps{Label: "添加模型", Icon: icon.Plus, Variant: comp.Primary, Size: comp.SizeSM}); btn.Clicked() && m.OnNew != nil {
			m.OnNew()
		}
	}, func() {
		if m.FormOpen {
			m.form(c)
		}
		t := theme.T(c)
		if len(m.Profiles) == 0 {
			pattern.EmptyState(c, pattern.EmptyStateProps{
				Icon: icon.Sparkles, Title: "还没有模型",
				Description: "添加一个 OpenAI-compatible 或 Anthropic 端点，填入 API Key 后即可对话。",
			})
			return
		}
		comp.Text(c, comp.TextProps{Text: "已配置的模型", Style: t.Text.Label, Color: t.Color.Fg.Muted})
		for _, profile := range m.Profiles {
			m.profileCard(c, profile)
		}
	})
}

func (m *Model) profileCard(c *ui.Context, profile models.Profile) {
	t := theme.T(c)
	comp.Card(c, comp.CardProps{Padding: t.Space.Px12, Build: func() {
		ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.Sparkles, Size: t.Size.IconMD})
			ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
				ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
					comp.Text(c, comp.TextProps{Text: profile.Name, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default})
					if profile.ID == m.ActiveID {
						comp.Badge(c, comp.BadgeProps{Label: "默认", Tone: comp.RoleSuccess})
					}
					comp.Badge(c, comp.BadgeProps{Label: profile.Family, Tone: comp.RoleNeutral})
				})
				comp.Text(c, comp.TextProps{Text: profile.BaseURL + " · " + profile.Model,
					Style: t.Text.Caption, Color: t.Color.Fg.Muted, MaxLines: 1})
			})
			if profile.ID != m.ActiveID {
				if btn := comp.Button(c, comp.ButtonProps{Label: "设为默认", Variant: comp.Ghost, Size: comp.SizeSM}); btn.Clicked() && m.OnSetMain != nil {
					m.OnSetMain(profile.ID)
				}
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: "编辑", Icon: icon.Pencil, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnEdit != nil {
				m.OnEdit(profile.ID)
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: "删除", Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM}); btn.Clicked() && m.OnDelete != nil {
				m.OnDelete(profile.ID)
			}
		})
		comp.Text(c, comp.TextProps{
			Text: fmt.Sprintf("上下文 %d · 最大输出 %d · 温度 %.1f · %s",
				profile.ContextWindow, profile.MaxOutput, profile.Temperature, keyState(profile.SecretRef)),
			Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
		})
	}})
}

func (m *Model) form(c *ui.Context) {
	t := theme.T(c)
	comp.Card(c, comp.CardProps{Padding: t.Space.Px16, Build: func() {
		title := "添加模型"
		if m.Form.ID != "" {
			title = "编辑模型"
		}
		comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		pattern.FormField(c, pattern.FormFieldProps{Label: "名称", Required: true, Build: func() {
			comp.Input(c, comp.InputProps{Value: &m.Form.Name, Placeholder: "我的模型", A11yName: "名称"})
		}})
		pattern.FormField(c, pattern.FormFieldProps{Label: "类型", Build: func() {
			selected := m.Form.Family
			comp.Select(c, comp.SelectProps[string]{
				Selected: &selected,
				Options: []comp.Option[string]{
					{Value: "openai-chat", Label: "OpenAI-compatible"},
					{Value: "anthropic", Label: "Anthropic"},
				},
				A11yName: "类型",
			})
			if selected != m.Form.Family {
				m.Form.Family = selected
			}
		}})
		pattern.FormField(c, pattern.FormFieldProps{Label: "Base URL", Build: func() {
			comp.Input(c, comp.InputProps{Value: &m.Form.BaseURL, Placeholder: "https://api.openai.com/v1", A11yName: "Base URL"})
		}})
		pattern.FormField(c, pattern.FormFieldProps{Label: "模型", Required: true, Build: func() {
			comp.Input(c, comp.InputProps{Value: &m.Form.Model, Placeholder: "gpt-4.1-mini", A11yName: "模型"})
		}})
		pattern.FormField(c, pattern.FormFieldProps{Label: "API Key", Help: "留空表示不修改已保存的密钥。", Build: func() {
			comp.Input(c, comp.InputProps{Value: &m.Form.APIKey, Placeholder: "sk-…", A11yName: "API Key"})
		}})
		ui.Row(c).Gap(t.Space.Px8).Children(func() {
			pattern.FormField(c, pattern.FormFieldProps{Label: "上下文", Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.Form.ContextWindow, Placeholder: "128000", A11yName: "上下文"})
			}})
			pattern.FormField(c, pattern.FormFieldProps{Label: "最大输出", Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.Form.MaxOutput, Placeholder: "4096", A11yName: "最大输出"})
			}})
			pattern.FormField(c, pattern.FormFieldProps{Label: "温度", Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.Form.Temperature, Placeholder: "0.7", A11yName: "温度"})
			}})
		})
		if m.Error != "" {
			comp.Text(c, comp.TextProps{Text: m.Error, Style: t.Text.Caption, Color: t.Color.Danger.Fg})
		}
		ui.Row(c).Gap(t.Space.Px6).Children(func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: "取消", Variant: comp.Ghost}); btn.Clicked() && m.OnCancel != nil {
				m.OnCancel()
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: "保存模型", Variant: comp.Primary}); btn.Clicked() && m.OnSave != nil {
				m.OnSave(m.Form)
			}
		})
	}})
}

func (m *Model) rolesPage(c *ui.Context) {
	m.page(c, "模型角色", "不同任务可以指向不同的配置档；没有指定时跟随默认模型。", nil, func() {
		t := theme.T(c)
		options := make([]comp.Option[string], 0, len(m.Profiles)+1)
		options = append(options, comp.Option[string]{Value: "", Label: "跟随默认"})
		for _, profile := range m.Profiles {
			options = append(options, comp.Option[string]{Value: profile.ID, Label: profile.Name})
		}
		rows := []struct {
			role  models.Role
			title string
			desc  string
		}{
			{models.RoleMain, "默认模型", "新对话使用的模型"},
			{models.RoleFast, "快速任务", "短问答、标题与轻量改写"},
			{models.RoleCompact, "压缩", "上下文摘要"},
			{models.RoleSubagent, "子任务", "子代理使用的模型"},
		}
		for _, row := range rows {
			row := row
			pattern.SettingsRow(c, pattern.SettingsRowProps{Title: row.title, Description: row.desc, Control: func() {
				selected := m.Roles[row.role]
				comp.Select(c, comp.SelectProps[string]{
					Selected: &selected, Options: options, A11yName: row.title,
				})
				if selected != m.Roles[row.role] && m.OnSetRole != nil {
					m.OnSetRole(row.role, selected)
				}
			}})
		}
		comp.Text(c, comp.TextProps{Text: "角色只保存配置档 ID；密钥仍然只属于配置档。",
			Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	})
}

func (m *Model) page(c *ui.Context, title, description string, action func(), body func()) {
	t := theme.T(c)
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Padding(t.Space.Px16, t.Space.Px24).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
				comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Heading, Color: t.Color.Fg.Default})
				comp.Text(c, comp.TextProps{Text: description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			})
			if action != nil {
				ui.Row(c).Gap(t.Space.Px6).Children(action)
			}
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(720).Margin(0, ui.Auto).
				Padding(0, t.Space.Px24, t.Space.Px32, t.Space.Px24).Gap(t.Space.Px12).Children(func() {
				if m.Message != "" {
					pattern.Banner(c, pattern.BannerProps{Title: "已保存", Text: m.Message, Tone: comp.RoleSuccess, OnDismiss: m.OnDismiss})
				}
				if m.Error != "" && !m.FormOpen {
					pattern.Banner(c, pattern.BannerProps{Title: "无法继续", Text: m.Error, Tone: comp.RoleDanger, OnDismiss: m.OnDismiss})
				}
				body()
			})
		})
	})
}

func keyState(ref string) string {
	if ref == "" {
		return "未保存密钥"
	}
	return "密钥已保存"
}

// ParseForm converts text fields, returning a profile and any validation error.
func ParseForm(form Form) (models.Profile, error) {
	contextWindow, err := strconv.Atoi(form.ContextWindow)
	if err != nil || contextWindow <= 0 {
		contextWindow = 128000
	}
	maxOutput, err := strconv.Atoi(form.MaxOutput)
	if err != nil || maxOutput <= 0 {
		maxOutput = 4096
	}
	temperature, err := strconv.ParseFloat(form.Temperature, 64)
	if err != nil || temperature < 0 || temperature > 2 {
		temperature = 0.7
	}
	family := form.Family
	if family == "" {
		family = "openai-chat"
	}
	return models.Profile{
		ID: form.ID, Name: form.Name, Family: family, BaseURL: form.BaseURL, Model: form.Model,
		ContextWindow: contextWindow, MaxOutput: maxOutput, Temperature: temperature,
	}, nil
}
