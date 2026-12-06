// Package settings renders the model profiles and role mapping pages. It is
// part of features/models so the pages use the module's own types.
package settings

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"poietica/internal/features/models"
	"poietica/internal/locales"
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
	// SchemaDialect is empty for the provider's default or "conservative" for
	// models that accept only the common function-calling subset.
	SchemaDialect string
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
	m.page(c, locales.ModelTitle(), locales.ModelDescription(), func() {
		btn := comp.Button(c, comp.ButtonProps{Label: locales.ModelAdd(), Icon: icon.Plus, Variant: comp.Primary, Size: comp.SizeSM})
		if btn.Clicked() && m.OnNew != nil {
			m.OnNew()
		}
	}, func() {
		if m.FormOpen {
			pattern.SettingsSection(c, pattern.SettingsSectionProps{Build: func() { m.form(c) }})
		}
		if len(m.Profiles) == 0 {
			pattern.SettingsSection(c, pattern.SettingsSectionProps{Build: func() {
				pattern.EmptyState(c, pattern.EmptyStateProps{
					Icon: icon.Sparkles, Title: locales.ModelEmptyTitle(),
					Description: locales.ModelEmptyDescription(),
				})
			}})
			return
		}
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: locales.ModelConfigured(),
			Build: func() {
				for i, profile := range m.Profiles {
					profile := profile
					if i > 0 {
						pattern.SettingsDivider(c)
					}
					m.profileRow(c, profile)
				}
			},
		})
	})
}

// profileRow is one configured profile, drawn as a settings row so the page
// matches every other settings surface.
func (m *Model) profileRow(c *ui.Context, profile models.Profile) {
	t := theme.T(c)
	pattern.SettingsRow(c, pattern.SettingsRowProps{
		Title:       profile.Name,
		Description: profile.BaseURL + " · " + profile.Model,
		Detail: func() {
			ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Wrap().Children(func() {
				if profile.ID == m.ActiveID {
					comp.Badge(c, comp.BadgeProps{Label: locales.ModelDefault(), Tone: comp.RoleSuccess})
				}
				comp.Badge(c, comp.BadgeProps{Label: profile.Family, Tone: comp.RoleNeutral})
				comp.Text(c, comp.TextProps{
					Text:  locales.ModelMeta(profile.ContextWindow, profile.MaxOutput, profile.Temperature, keyState(profile.SecretRef)),
					Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
			})
		},
		Control: func() {
			if profile.ID != m.ActiveID {
				if btn := comp.Button(c, comp.ButtonProps{Label: locales.ModelSetDefault(), Variant: comp.Ghost, Size: comp.SizeSM}); btn.Clicked() && m.OnSetMain != nil {
					m.OnSetMain(profile.ID)
				}
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.ModelEdit(), Icon: icon.Pencil, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnEdit != nil {
				m.OnEdit(profile.ID)
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.ModelDelete(), Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM}); btn.Clicked() && m.OnDelete != nil {
				m.OnDelete(profile.ID)
			}
		},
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
						comp.Badge(c, comp.BadgeProps{Label: locales.ModelDefault(), Tone: comp.RoleSuccess})
					}
					comp.Badge(c, comp.BadgeProps{Label: profile.Family, Tone: comp.RoleNeutral})
				})
				comp.Text(c, comp.TextProps{Text: profile.BaseURL + " · " + profile.Model,
					Style: t.Text.Caption, Color: t.Color.Fg.Muted, MaxLines: 1})
			})
			if profile.ID != m.ActiveID {
				if btn := comp.Button(c, comp.ButtonProps{Label: locales.ModelSetDefault(), Variant: comp.Ghost, Size: comp.SizeSM}); btn.Clicked() && m.OnSetMain != nil {
					m.OnSetMain(profile.ID)
				}
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.ModelEdit(), Icon: icon.Pencil, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnEdit != nil {
				m.OnEdit(profile.ID)
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.ModelDelete(), Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM}); btn.Clicked() && m.OnDelete != nil {
				m.OnDelete(profile.ID)
			}
		})
		comp.Text(c, comp.TextProps{
			Text:  locales.ModelMeta(profile.ContextWindow, profile.MaxOutput, profile.Temperature, keyState(profile.SecretRef)),
			Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
		})
	}})
}

func (m *Model) form(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Padding(t.Space.Px16).Gap(t.Space.Px12).Children(func() {
		title := locales.ModelAddTitle()
		if m.Form.ID != "" {
			title = locales.ModelEditTitle()
		}
		comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		pattern.FormField(c, pattern.FormFieldProps{Label: locales.ModelName(), Required: true, Build: func() {
			comp.Input(c, comp.InputProps{Value: &m.Form.Name, Placeholder: locales.ModelNamePlaceholder(), A11yName: locales.ModelName()})
		}})
		pattern.FormField(c, pattern.FormFieldProps{Label: locales.ModelType(), Build: func() {
			selected := m.Form.Family
			comp.Select(c, comp.SelectProps[string]{
				Selected: &selected,
				Options: []comp.Option[string]{
					{Value: "openai-chat", Label: "OpenAI-compatible"},
					{Value: "anthropic", Label: "Anthropic"},
				},
				A11yName: locales.ModelType(),
			})
			if selected != m.Form.Family {
				m.Form.Family = selected
			}
		}})
		pattern.FormField(c, pattern.FormFieldProps{Label: "Base URL", Build: func() {
			comp.Input(c, comp.InputProps{Value: &m.Form.BaseURL, Placeholder: "https://api.openai.com/v1", A11yName: "Base URL"})
		}})
		pattern.FormField(c, pattern.FormFieldProps{Label: locales.ModelModel(), Required: true, Build: func() {
			comp.Input(c, comp.InputProps{Value: &m.Form.Model, Placeholder: "gpt-4.1-mini", A11yName: locales.ModelModel()})
		}})
		pattern.FormField(c, pattern.FormFieldProps{Label: locales.ModelAPIKey(), Help: locales.ModelAPIKeyHelp(), Build: func() {
			comp.Input(c, comp.InputProps{Value: &m.Form.APIKey, Placeholder: "sk-…", A11yName: locales.ModelAPIKey()})
		}})
		pattern.FormField(c, pattern.FormFieldProps{
			Label: locales.ModelDialect(),
			Help:  locales.ModelDialectHelp(),
			Build: func() {
				selected := m.Form.SchemaDialect
				comp.Select(c, comp.SelectProps[string]{
					Selected: &selected,
					Options: []comp.Option[string]{
						{Value: "", Label: locales.ModelDialectDefault()},
						{Value: "conservative", Label: locales.ModelDialectConservative()},
					},
					A11yName: locales.ModelDialect(),
				})
				if selected != m.Form.SchemaDialect {
					m.Form.SchemaDialect = selected
				}
			},
		})
		ui.Row(c).Gap(t.Space.Px8).Children(func() {
			pattern.FormField(c, pattern.FormFieldProps{Label: locales.ModelContext(), Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.Form.ContextWindow, Placeholder: "128000", A11yName: locales.ModelContext()})
			}})
			pattern.FormField(c, pattern.FormFieldProps{Label: locales.ModelMaxOutput(), Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.Form.MaxOutput, Placeholder: "4096", A11yName: locales.ModelMaxOutput()})
			}})
			pattern.FormField(c, pattern.FormFieldProps{Label: locales.ModelTemperature(), Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.Form.Temperature, Placeholder: "0.7", A11yName: locales.ModelTemperature()})
			}})
		})
		if m.Error != "" {
			comp.Text(c, comp.TextProps{Text: m.Error, Style: t.Text.Caption, Color: t.Color.Danger.Fg})
		}
		ui.Row(c).Gap(t.Space.Px6).Children(func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.ModelCancel(), Variant: comp.Ghost}); btn.Clicked() && m.OnCancel != nil {
				m.OnCancel()
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.ModelSave(), Variant: comp.Primary}); btn.Clicked() && m.OnSave != nil {
				m.OnSave(m.Form)
			}
		})
	})
}

func (m *Model) rolesPage(c *ui.Context) {
	m.page(c, locales.ModelRolesTitle(), locales.ModelRolesDescription(), nil, func() {
		t := theme.T(c)
		options := make([]comp.Option[string], 0, len(m.Profiles)+1)
		options = append(options, comp.Option[string]{Value: "", Label: locales.ModelFollowDefault()})
		for _, profile := range m.Profiles {
			options = append(options, comp.Option[string]{Value: profile.ID, Label: profile.Name})
		}
		rows := []struct {
			role  models.Role
			title string
			desc  string
		}{
			{models.RoleMain, locales.ModelRoleMain(), locales.ModelRoleMainDescription()},
			{models.RoleFast, locales.ModelRoleFast(), locales.ModelRoleFastDescription()},
			{models.RoleCompact, locales.ModelRoleCompact(), locales.ModelRoleCompactDescription()},
			{models.RoleSubagent, locales.ModelRoleSubagent(), locales.ModelRoleSubagentDescription()},
		}
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: locales.ModelRolesTitle(),
			Build: func() {
				for i, row := range rows {
					row := row
					pattern.SettingsRow(c, pattern.SettingsRowProps{
						Title: row.title, Description: row.desc, Divider: i > 0,
						Control: func() {
							selected := m.Roles[row.role]
							comp.Select(c, comp.SelectProps[string]{
								Selected: &selected, Options: options, A11yName: row.title,
							})
							if selected != m.Roles[row.role] && m.OnSetRole != nil {
								m.OnSetRole(row.role, selected)
							}
						},
					})
				}
			},
		})
		comp.Text(c, comp.TextProps{Text: locales.ModelRolesFootnote(),
			Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	})
}

func (m *Model) page(c *ui.Context, title, description string, action func(), body func()) {
	pattern.SettingsPage(c, pattern.SettingsPageProps{
		Title:       title,
		Description: description,
		Action:      action,
		Body: func() {
			if m.Message != "" {
				pattern.Banner(c, pattern.BannerProps{Title: locales.ModelSaved(), Text: m.Message, Tone: comp.RoleSuccess, OnDismiss: m.OnDismiss})
			}
			if m.Error != "" && !m.FormOpen {
				pattern.Banner(c, pattern.BannerProps{Title: locales.ModelCannotContinue(), Text: m.Error, Tone: comp.RoleDanger, OnDismiss: m.OnDismiss})
			}
			body()
		},
	})
}
func keyState(ref string) string {
	if ref == "" {
		return locales.ModelKeyMissing()
	}
	return locales.ModelKeySaved()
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
		Caps: models.Caps{SchemaDialect: form.SchemaDialect},
	}, nil
}
