// Package settings renders the model profiles and role mapping pages. It is
// part of features/models so the pages use the module's own types.
package settings

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/features/models"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// Form is the profile editor. The signals live as long as the Model, so the
// fields keep what the user typed while the page mounts and unmounts.
type Form struct {
	ID            string
	Name          *ui.Signal[string]
	Family        *ui.Signal[string]
	BaseURL       *ui.Signal[string]
	Model         *ui.Signal[string]
	APIKey        *ui.Signal[string]
	ContextWindow *ui.Signal[string]
	MaxOutput     *ui.Signal[string]
	Temperature   *ui.Signal[string]
	// SchemaDialect is empty for the provider's default or "conservative" for
	// models that accept only the common function-calling subset.
	SchemaDialect *ui.Signal[string]
}

// FormValues is a plain snapshot of the editor.
type FormValues struct {
	ID            string
	Name          string
	Family        string
	BaseURL       string
	Model         string
	APIKey        string
	ContextWindow string
	MaxOutput     string
	Temperature   string
	SchemaDialect string
}

// NewForm returns a Form with its signals made.
func NewForm() *Form {
	f := &Form{}
	f.ensure()
	return f
}

func (f *Form) ensure() {
	if f.Name == nil {
		f.Name = ui.NewSignal("")
	}
	if f.Family == nil {
		f.Family = ui.NewSignal("")
	}
	if f.BaseURL == nil {
		f.BaseURL = ui.NewSignal("")
	}
	if f.Model == nil {
		f.Model = ui.NewSignal("")
	}
	if f.APIKey == nil {
		f.APIKey = ui.NewSignal("")
	}
	if f.ContextWindow == nil {
		f.ContextWindow = ui.NewSignal("")
	}
	if f.MaxOutput == nil {
		f.MaxOutput = ui.NewSignal("")
	}
	if f.Temperature == nil {
		f.Temperature = ui.NewSignal("")
	}
	if f.SchemaDialect == nil {
		f.SchemaDialect = ui.NewSignal("")
	}
}

// SetValues loads the editor from a snapshot.
func (f *Form) SetValues(v FormValues) {
	f.ensure()
	f.ID = v.ID
	f.Name.Set(v.Name)
	f.Family.Set(v.Family)
	f.BaseURL.Set(v.BaseURL)
	f.Model.Set(v.Model)
	f.APIKey.Set(v.APIKey)
	f.ContextWindow.Set(v.ContextWindow)
	f.MaxOutput.Set(v.MaxOutput)
	f.Temperature.Set(v.Temperature)
	f.SchemaDialect.Set(v.SchemaDialect)
}

// Values returns the editor's current contents.
func (f *Form) Values() FormValues {
	f.ensure()
	return FormValues{
		ID:            f.ID,
		Name:          f.Name.Get(),
		Family:        f.Family.Get(),
		BaseURL:       f.BaseURL.Get(),
		Model:         f.Model.Get(),
		APIKey:        f.APIKey.Get(),
		ContextWindow: f.ContextWindow.Get(),
		MaxOutput:     f.MaxOutput.Get(),
		Temperature:   f.Temperature.Get(),
		SchemaDialect: f.SchemaDialect.Get(),
	}
}

type Model struct {
	Profiles *ui.Signal[[]models.Profile]
	ActiveID *ui.Signal[string]
	Roles    *ui.Signal[map[models.Role]string]

	FormOpen *ui.Signal[bool]
	Form     *Form
	Error    *ui.Signal[string]
	Message  *ui.Signal[string]

	OnNew     func()
	OnEdit    func(id string)
	OnDelete  func(id string)
	OnSetMain func(id string)
	OnSetRole func(role models.Role, id string)
	OnSave    func(form FormValues)
	OnCancel  func()
	OnDismiss func()
}

// NewModel returns a Model with its signals made.
func NewModel() *Model {
	m := &Model{Form: NewForm()}
	m.ensure()
	return m
}

func (m *Model) ensure() {
	if m.Profiles == nil {
		m.Profiles = ui.NewSignalFunc([]models.Profile(nil), nil)
	}
	if m.ActiveID == nil {
		m.ActiveID = ui.NewSignal("")
	}
	if m.Roles == nil {
		m.Roles = ui.NewSignalFunc(map[models.Role]string{}, nil)
	}
	if m.FormOpen == nil {
		m.FormOpen = ui.NewSignal(false)
	}
	if m.Form == nil {
		m.Form = NewForm()
	}
	m.Form.ensure()
	if m.Error == nil {
		m.Error = ui.NewSignal("")
	}
	if m.Message == nil {
		m.Message = ui.NewSignal("")
	}
}

func Handles(section string) bool { return section == "providers" || section == "roles" }

func (m *Model) Page(section string) {
	m.ensure()
	switch section {
	case "roles":
		m.rolesPage()
	default:
		m.providersPage()
	}
}

func (m *Model) providersPage() {
	action := func() {
		comp.Button(comp.ButtonProps{Label: locales.ModelAdd(), Icon: icon.Plus, Variant: comp.Primary, Size: comp.SizeSM}).
			OnClick(func() {
				if m.OnNew != nil {
					m.OnNew()
				}
			})
	}
	m.page(locales.ModelTitle(), locales.ModelDescription(), action, func() {
		ui.Show(func() bool { return m.FormOpen.Get() }, func() {
			pattern.SettingsSection(pattern.SettingsSectionProps{Build: func() { m.form() }})
		})
		ui.Dynamic(func() {
			profiles := m.Profiles.Get()
			if len(profiles) == 0 {
				pattern.SettingsSection(pattern.SettingsSectionProps{Build: func() {
					pattern.EmptyState(pattern.EmptyStateProps{
						Icon: icon.Sparkles, Title: locales.ModelEmptyTitle(),
						Description: locales.ModelEmptyDescription(),
					})
				}})
				return
			}
			pattern.SettingsSection(pattern.SettingsSectionProps{
				Title: locales.ModelConfigured(),
				Build: func() {
					for i, profile := range profiles {
						profile := profile
						if i > 0 {
							pattern.SettingsDivider()
						}
						m.profileRow(profile)
					}
				},
			})
		})
	})
}

// profileRow is one configured profile, drawn as a settings row so the page
// matches every other settings surface.
func (m *Model) profileRow(profile models.Profile) {
	t := theme.T()
	active := func() bool { return m.ActiveID.Get() == profile.ID }
	pattern.SettingsRow(pattern.SettingsRowProps{
		Title:       profile.Name,
		Description: profile.BaseURL + " · " + profile.Model,
		Detail: func() {
			ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Show(active, func() {
					comp.Badge(comp.BadgeProps{Label: locales.ModelDefault(), Tone: comp.RoleSuccess})
				})
				comp.Badge(comp.BadgeProps{Label: profile.Family, Tone: comp.RoleNeutral})
				comp.Text(comp.TextProps{
					Text:  locales.ModelMeta(profile.ContextWindow, profile.MaxOutput, profile.Temperature, keyState(profile.SecretRef)),
					Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
			})
		},
		Control: func() {
			ui.Show(func() bool { return !active() }, func() {
				comp.Button(comp.ButtonProps{Label: locales.ModelSetDefault(), Variant: comp.Ghost, Size: comp.SizeSM}).
					OnClick(func() {
						if m.OnSetMain != nil {
							m.OnSetMain(profile.ID)
						}
					})
			})
			comp.Button(comp.ButtonProps{Label: locales.ModelEdit(), Icon: icon.Pencil, Variant: comp.Secondary, Size: comp.SizeSM}).
				OnClick(func() {
					if m.OnEdit != nil {
						m.OnEdit(profile.ID)
					}
				})
			comp.Button(comp.ButtonProps{Label: locales.ModelDelete(), Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM}).
				OnClick(func() {
					if m.OnDelete != nil {
						m.OnDelete(profile.ID)
					}
				})
		},
	})
}

func (m *Model) form() {
	t := theme.T()
	ui.Column().Style(s.Padding(t.Space.Px16), s.Gap(t.Space.Px12)).Children(func() {
		title := locales.ModelAddTitle()
		if m.Form.ID != "" {
			title = locales.ModelEditTitle()
		}
		comp.Text(comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		pattern.FormField(pattern.FormFieldProps{Label: locales.ModelName(), Required: true, Build: func() {
			comp.Input(comp.InputProps{Value: m.Form.Name, Placeholder: locales.ModelNamePlaceholder(), A11yName: locales.ModelName()})
		}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.ModelType(), Build: func() {
			comp.Select(comp.SelectProps[string]{
				Selected: m.Form.Family,
				Options: []comp.Option[string]{
					{Value: "openai-chat", Label: "OpenAI-compatible"},
					{Value: "openai-responses", Label: "OpenAI Responses"},
					{Value: "anthropic", Label: "Anthropic"},
				},
				A11yName: locales.ModelType(),
			})
		}})
		pattern.FormField(pattern.FormFieldProps{Label: "Base URL", Build: func() {
			comp.Input(comp.InputProps{Value: m.Form.BaseURL, Placeholder: "https://api.openai.com/v1", A11yName: "Base URL"})
		}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.ModelModel(), Required: true, Build: func() {
			comp.Input(comp.InputProps{Value: m.Form.Model, Placeholder: "gpt-4.1-mini", A11yName: locales.ModelModel()})
		}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.ModelAPIKey(), Help: locales.ModelAPIKeyHelp(), Build: func() {
			comp.Input(comp.InputProps{Value: m.Form.APIKey, Placeholder: "sk-…", A11yName: locales.ModelAPIKey()})
		}})
		pattern.FormField(pattern.FormFieldProps{
			Label: locales.ModelDialect(),
			Help:  locales.ModelDialectHelp(),
			Build: func() {
				comp.Select(comp.SelectProps[string]{
					Selected: m.Form.SchemaDialect,
					Options: []comp.Option[string]{
						{Value: "", Label: locales.ModelDialectDefault()},
						{Value: "conservative", Label: locales.ModelDialectConservative()},
					},
					A11yName: locales.ModelDialect(),
				})
			},
		})
		ui.Row().Style(s.Gap(t.Space.Px8)).Children(func() {
			pattern.FormField(pattern.FormFieldProps{Label: locales.ModelContext(), Build: func() {
				comp.Input(comp.InputProps{Value: m.Form.ContextWindow, Placeholder: "128000", A11yName: locales.ModelContext()})
			}})
			pattern.FormField(pattern.FormFieldProps{Label: locales.ModelMaxOutput(), Build: func() {
				comp.Input(comp.InputProps{Value: m.Form.MaxOutput, Placeholder: "4096", A11yName: locales.ModelMaxOutput()})
			}})
			pattern.FormField(pattern.FormFieldProps{Label: locales.ModelTemperature(), Build: func() {
				comp.Input(comp.InputProps{Value: m.Form.Temperature, Placeholder: "0.7", A11yName: locales.ModelTemperature()})
			}})
		})
		ui.Show(func() bool { return m.Error.Get() != "" }, func() {
			comp.Text(comp.TextProps{Text: m.Error.Peek(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
		})
		ui.Row().Style(s.Gap(t.Space.Px6)).Children(func() {
			comp.Button(comp.ButtonProps{Label: locales.ModelCancel(), Variant: comp.Ghost}).
				OnClick(func() {
					if m.OnCancel != nil {
						m.OnCancel()
					}
				})
			comp.Button(comp.ButtonProps{Label: locales.ModelSave(), Variant: comp.Primary}).
				OnClick(func() {
					if m.OnSave != nil {
						m.OnSave(m.Form.Values())
					}
				})
		})
	})
}

func (m *Model) rolesPage() {
	m.page(locales.ModelRolesTitle(), locales.ModelRolesDescription(), nil, func() {
		t := theme.T()
		options := make([]comp.Option[string], 0, len(m.Profiles.Get())+1)
		options = append(options, comp.Option[string]{Value: "", Label: locales.ModelFollowDefault()})
		for _, profile := range m.Profiles.Get() {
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
		pattern.SettingsSection(pattern.SettingsSectionProps{
			Title: locales.ModelRolesTitle(),
			Build: func() {
				for i, row := range rows {
					row := row
					selected := ui.NewSignal(m.Roles.Get()[row.role])
					first := true
					role := row.role
					ui.Watch(selected.Get, func(v, prev string) {
						if first {
							first = false
							return
						}
						if m.OnSetRole != nil {
							m.OnSetRole(role, v)
						}
					})
					pattern.SettingsRow(pattern.SettingsRowProps{
						Title: row.title, Description: row.desc, Divider: i > 0,
						Control: func() {
							comp.Select(comp.SelectProps[string]{
								Selected: selected, Options: options, A11yName: row.title,
							})
						},
					})
				}
			},
		})
		comp.Text(comp.TextProps{Text: locales.ModelRolesFootnote(),
			Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	})
}

func (m *Model) page(title, description string, action func(), body func()) {
	pattern.SettingsPage(pattern.SettingsPageProps{
		Title:       title,
		Description: description,
		Action:      action,
		Body: func() {
			// The banners are a dynamic region: they follow the message and the
			// error, so a second save replaces the text instead of being read
			// once at mount.
			ui.Dynamic(func() {
				if msg := m.Message.Get(); msg != "" {
					pattern.Banner(pattern.BannerProps{Title: locales.ModelSaved(), Text: msg, Tone: comp.RoleSuccess, OnDismiss: m.OnDismiss})
				}
				if msg := m.Error.Get(); msg != "" && !m.FormOpen.Get() {
					pattern.Banner(pattern.BannerProps{Title: locales.ModelCannotContinue(), Text: msg, Tone: comp.RoleDanger, OnDismiss: m.OnDismiss})
				}
			})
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
func ParseForm(form FormValues) (models.Profile, error) {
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
