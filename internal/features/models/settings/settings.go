// Package settings renders the model profiles and role mapping pages. It is
// part of features/models so the pages use the module's own types.
package settings

import (
	"net/url"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/features/models"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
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

	// Hidden is the set of profile IDs the composer's picker leaves out; the
	// page's switches write it and the composer reads it, so both sides share
	// one list.
	Hidden *ui.Signal[[]string]
	// Query, ShowAll and OpenProvider are the page's own view state: the model
	// search, whether the list is expanded past the first rows, and the one
	// provider whose panel is open.
	Query        *ui.Signal[string]
	ShowAll      *ui.Signal[bool]
	OpenProvider *ui.Signal[string]

	FormOpen *ui.Signal[bool]
	Form     *Form
	Error    *ui.Signal[string]
	Message  *ui.Signal[string]

	OnNew           func()
	OnEdit          func(id string)
	OnDelete        func(id string)
	OnSetMain       func(id string)
	OnSetRole       func(role models.Role, id string)
	OnSave          func(form FormValues)
	OnCancel        func()
	OnDismiss       func()
	OnRefresh       func()
	OnToggle        func(id string, visible bool)
	OnAddToProvider func(provider string)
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
	if m.Hidden == nil {
		m.Hidden = ui.NewSignalFunc([]string(nil), nil)
	}
	if m.Query == nil {
		m.Query = ui.NewSignal("")
	}
	if m.ShowAll == nil {
		m.ShowAll = ui.NewSignal(false)
	}
	if m.OpenProvider == nil {
		m.OpenProvider = ui.NewSignal("")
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

// collapsedModels is how many configured models the card lists before the
// "show all" link appears, as the reference page does.
const collapsedModels = 8

// providersPage follows the reference's models page: the configured models as
// one searchable card of switches, then the providers those models belong to.
func (m *Model) providersPage() {
	t := theme.T()
	m.page(locales.ModelTitle(), nil, func() {
		ui.Show(func() bool { return m.FormOpen.Get() }, func() {
			pattern.SettingsSection(pattern.SettingsSectionProps{Build: func() { m.form() }})
		})
		ui.Column().Style(s.Gap(t.Space.Px20)).Children(func() {
			m.configuredModels()
			ui.Dynamic(func() { m.providerWorkspace() })
		})
	})
}

// configuredModels is the searchable list of every profile. The toolbar and
// the card are made once; only the rows and the link below follow the query,
// the switches and the profiles, so typing never remakes the field.
func (m *Model) configuredModels() {
	t := theme.T()
	ui.Column().Style(s.Gap(t.Space.Px8)).Children(func() {
		sectionHeader(locales.ModelConfigured(), nil)
		pattern.SettingsCard(func() {
			ui.Column().Style(s.Padding(t.Space.Px8, 0)).Children(func() {
				m.modelToolbar()
				pattern.SettingsDivider()
				ui.Dynamic(func() { m.modelList() })
			})
		})
		ui.Dynamic(func() { m.showAllLink() })
	})
}

func (m *Model) modelToolbar() {
	t := theme.T()
	ui.Row().Style(
		s.Padding(0, pattern.SettingsRowPaddingX, t.Space.Px8, pattern.SettingsRowPaddingX),
		s.Gap(t.Space.Px6), s.Align(s.Center),
	).Children(func() {
		comp.Input(comp.InputProps{
			Value: m.Query, Placeholder: locales.ModelSearchPlaceholder(),
			A11yName: locales.ModelSearchA11y(),
		}).Style(s.Grow(1))
		refresh := comp.IconButton(comp.IconButtonProps{
			Icon: icon.Refresh, Variant: comp.Ghost, Size: comp.SizeSM,
			A11yName: locales.ModelRefreshMeta(),
		}).Style(s.Width(28), s.Height(28))
		refresh.OnClick(func() {
			if m.OnRefresh != nil {
				m.OnRefresh()
			}
		})
	})
}

// modelList is the card's rows: the model's name and context on the left, and
// the switch that keeps it in or out of the composer's picker on the right.
func (m *Model) modelList() {
	t := theme.T()
	profiles := m.Profiles.Get()
	query := strings.TrimSpace(m.Query.Get())
	hidden := hiddenIDs(m.Hidden.Get())
	matched := matchProfiles(profiles, query)
	if query == "" && !m.ShowAll.Get() && len(matched) > collapsedModels {
		matched = matched[:collapsedModels]
	}
	if len(matched) == 0 {
		text := locales.ModelListEmpty()
		if len(profiles) > 0 {
			text = locales.ModelSearchEmpty()
		}
		comp.Text(comp.TextProps{Text: text, Style: t.Text.Micro, Color: t.Color.Fg.Muted}).
			Style(s.Padding(t.Space.Px16, pattern.SettingsRowPaddingX))
		return
	}
	for i, profile := range matched {
		if i > 0 {
			pattern.SettingsDivider()
		}
		m.modelRow(profile, !hidden[profile.ID])
	}
}

func (m *Model) modelRow(profile models.Profile, visible bool) {
	t := theme.T()
	ui.Row().Style(
		s.Padding(t.Space.Px8, pattern.SettingsRowPaddingX),
		s.Gap(t.Space.Px16), s.Align(s.Center),
	).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px2)).Children(func() {
			comp.Text(comp.TextProps{Text: profile.Name, Style: t.Text.Body, Color: t.Color.Fg.Default}).
				Style(s.FontSize(13), s.FontWeight(500), s.MaxLines(1))
			comp.Text(comp.TextProps{
				Text:  locales.ModelRowMeta(profile.Model, formatCount(profile.ContextWindow)),
				Style: t.Text.Micro, Color: t.Color.Fg.Muted,
			}).Style(s.MaxLines(1))
		})
		// The switch writes the hidden list through the caller; the row's own
		// signal is what the track follows this frame.
		on := ui.NewSignal(visible)
		comp.Switch(comp.SwitchProps{On: on, A11yName: locales.ModelShowInPicker(profile.Name)})
		first := true
		ui.Watch(on.Get, func(v, _ bool) {
			if first {
				first = false
				return
			}
			if m.OnToggle != nil {
				m.OnToggle(profile.ID, v)
			}
		})
	})
}

func (m *Model) showAllLink() {
	t := theme.T()
	if strings.TrimSpace(m.Query.Get()) != "" || len(m.Profiles.Get()) <= collapsedModels {
		return
	}
	showAll := m.ShowAll.Get()
	label := locales.ModelShowAll()
	if showAll {
		label = locales.ModelShowLess()
	}
	link := ui.ButtonBase().Style(
		s.Width(s.Fill), s.Padding(0, 0, 0, pattern.SettingsRowPaddingX),
		s.Margin(-t.Space.Px4, 0, 0, 0),
		s.Justify(s.Start), s.Align(s.Center),
	).Label(label)
	link.Children(func() {
		comp.Text(comp.TextProps{Text: label, Style: t.Text.Micro, Color: t.Color.Accent.Fg})
	})
	link.OnClick(func() { m.ShowAll.Set(!showAll) })
}

// providerWorkspace is the providers card: one row per vendor, opening on the
// one whose models the user is looking at.
func (m *Model) providerWorkspace() {
	t := theme.T()
	profiles := m.Profiles.Get()
	providers := providerGroups(profiles)
	open := m.OpenProvider.Get()
	activeID := m.ActiveID.Get()
	ui.Column().Style(s.Gap(t.Space.Px8)).Children(func() {
		sectionHeader(locales.ModelProviderLabel(), func() {
			add := comp.Button(comp.ButtonProps{
				Label: locales.ModelAddProvider(), Icon: icon.Plus,
				Variant: comp.Ghost, Size: comp.SizeSM,
			}).Style(s.Background(t.Color.Bg.InputHover))
			add.OnClick(func() {
				if m.OnNew != nil {
					m.OnNew()
				}
			})
		})
		pattern.SettingsCard(func() {
			if len(providers) == 0 {
				comp.Text(comp.TextProps{Text: locales.ModelProviderEmpty(), Style: t.Text.Micro, Color: t.Color.Fg.Muted}).
					Style(s.Padding(t.Space.Px16, pattern.SettingsRowPaddingX))
				return
			}
			for i, prov := range providers {
				if i > 0 {
					cardRule(t)
				}
				m.providerItem(prov, activeID, prov.Name == open)
			}
		})
	})
}

func (m *Model) providerItem(prov providerGroup, activeID string, open bool) {
	t := theme.T()
	row := ui.ButtonBase().Style(
		s.Width(s.Fill), s.Padding(t.Space.Px12, pattern.SettingsRowPaddingX),
		s.Gap(t.Space.Px12), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.Pressed(s.Background(t.Color.State.Hover)),
	).Label(prov.Name)
	row.Children(func() {
		ui.Row().Style(s.Grow(1), s.Gap(t.Space.Px8), s.Align(s.Center)).Children(func() {
			comp.Text(comp.TextProps{Text: prov.Name, Style: t.Text.Body, Color: t.Color.Fg.Default}).
				Style(s.FontSize(13), s.FontWeight(500), s.MaxLines(1))
			ui.Row().Style(
				s.Padding(1, t.Space.Px6), s.Radius(t.Radius.Pill),
				s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Divider),
			).Children(func() {
				comp.Text(comp.TextProps{Text: locales.ModelProviderCustom(), Style: t.Text.Caption, Color: t.Color.Fg.Muted}).
					Style(s.FontSize(10), s.LineHeight(1.4))
			})
		})
		ui.Row().Style(s.Gap(t.Space.Px8), s.Align(s.Center)).Children(func() {
			comp.Text(comp.TextProps{
				Text:  locales.ModelProviderCount(len(prov.Profiles)),
				Style: t.Text.Micro, Color: t.Color.Fg.Muted,
			})
			comp.Icon(comp.IconProps{Name: icon.Chevron, Size: t.Size.IconMD, Color: t.Color.Fg.Muted}).
				Style(s.Rotate(func() float32 {
					if open {
						return 180
					}
					return 0
				}))
		})
	})
	row.OnClick(func() {
		if open {
			m.OpenProvider.Set("")
		} else {
			m.OpenProvider.Set(prov.Name)
		}
	})
	if open {
		m.providerPanel(prov, activeID)
	}
}

// providerPanel lists the provider's models with the actions that used to sit
// on every row of the flat list.
func (m *Model) providerPanel(prov providerGroup, activeID string) {
	t := theme.T()
	cardRule(t)
	ui.Column().Style(s.Padding(t.Space.Px8, pattern.SettingsRowPaddingX, t.Space.Px12, pattern.SettingsRowPaddingX)).Children(func() {
		for i, profile := range prov.Profiles {
			if i > 0 {
				pattern.SettingsDivider()
			}
			m.providerModelRow(prov.Name, activeID, profile)
		}
		add := ui.ButtonBase().Style(
			s.Width(s.Fill), s.Padding(t.Space.Px6, 0), s.Gap(t.Space.Px6),
			s.Margin(t.Space.Px4, 0, 0, 0), s.Justify(s.Start), s.Align(s.Center),
		).Label(locales.ModelAdd())
		add.Children(func() {
			comp.Icon(comp.IconProps{Name: icon.Plus, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
			comp.Text(comp.TextProps{Text: locales.ModelAdd(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		})
		add.OnClick(func() {
			if m.OnAddToProvider != nil {
				m.OnAddToProvider(prov.Name)
			}
		})
	})
}

func (m *Model) providerModelRow(providerName, activeID string, profile models.Profile) {
	t := theme.T()
	active := activeID == profile.ID
	ui.Row().Style(s.Padding(t.Space.Px8, 0), s.Gap(t.Space.Px12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px2)).Children(func() {
			ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(func() {
				comp.Text(comp.TextProps{Text: modelName(providerName, profile.Name), Style: t.Text.Body, Color: t.Color.Fg.Default}).
					Style(s.FontSize(13), s.FontWeight(500), s.MaxLines(1))
				if active {
					comp.Badge(comp.BadgeProps{Label: locales.ModelDefault(), Tone: comp.RoleSuccess})
				}
			})
			comp.Text(comp.TextProps{Text: profile.BaseURL + " · " + profile.Model, Style: t.Text.Micro, Color: t.Color.Fg.Muted}).
				Style(s.MaxLines(1))
		})
		ui.Show(func() bool { return !active }, func() {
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
	})
}

// sectionHeader is a settings section's small label with an optional trailing
// control. The trailing inset matches a card row's control column.
func sectionHeader(label string, action func()) {
	t := theme.T()
	ui.Row().Style(
		s.Padding(0, pattern.SettingsRowPaddingX+1, 0, 0),
		s.Gap(t.Space.Px12), s.Align(s.Center),
	).Children(func() {
		comp.Text(comp.TextProps{Text: label, Style: t.Text.Caption, Color: t.Color.Fg.Muted}).
			Style(s.FontSize(11), s.FontWeight(600), s.Grow(1))
		if action != nil {
			action()
		}
	})
}

// cardRule is the hairline between a provider and the one above it: it spans
// the whole card, unlike the inset rules between a card's rows.
func cardRule(t *token.Set) {
	ui.Box().Style(s.Height(t.Border.Hairline), s.Width(s.Fill), s.Background(t.Color.Border.Divider))
}

type providerGroup struct {
	Name     string
	Profiles []models.Profile
}

// ProviderOf returns the vendor a profile belongs to: the prefix before its
// "Provider · Model" separator, or the endpoint's host when the name carries
// no prefix. The app uses it to prefill a new model for the right provider.
func ProviderOf(profile models.Profile) string {
	if i := strings.Index(profile.Name, " · "); i > 0 {
		if prefix := strings.TrimSpace(profile.Name[:i]); prefix != "" {
			return prefix
		}
	}
	if u, err := url.Parse(profile.BaseURL); err == nil && u.Host != "" {
		return u.Host
	}
	return locales.ModelProviderCustom()
}

func providerGroups(profiles []models.Profile) []providerGroup {
	out := make([]providerGroup, 0, len(profiles))
	index := make(map[string]int, len(profiles))
	for _, profile := range profiles {
		name := ProviderOf(profile)
		i, ok := index[name]
		if !ok {
			i = len(out)
			index[name] = i
			out = append(out, providerGroup{Name: name})
		}
		out[i].Profiles = append(out[i].Profiles, profile)
	}
	return out
}

// modelName hides the provider prefix inside that provider's own panel.
func modelName(providerName, name string) string {
	trimmed := strings.TrimSpace(name)
	if rest := strings.TrimSpace(strings.TrimPrefix(trimmed, providerName+" · ")); rest != "" {
		return rest
	}
	return trimmed
}

func matchProfiles(profiles []models.Profile, query string) []models.Profile {
	if query == "" {
		return profiles
	}
	needle := strings.ToLower(query)
	out := make([]models.Profile, 0, len(profiles))
	for _, profile := range profiles {
		if strings.Contains(strings.ToLower(profile.Name), needle) ||
			strings.Contains(strings.ToLower(profile.Model), needle) ||
			strings.Contains(strings.ToLower(profile.BaseURL), needle) {
			out = append(out, profile)
		}
	}
	return out
}

func hiddenIDs(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// formatCount groups thousands, as the reference's model rows show them.
func formatCount(n int) string {
	out := strconv.Itoa(n)
	if n < 1000 {
		return out
	}
	var b strings.Builder
	for i, r := range out {
		if i > 0 && (len(out)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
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
	m.page(locales.ModelRolesTitle(), nil, func() {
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

func (m *Model) page(title string, action func(), body func()) {
	pattern.SettingsPage(pattern.SettingsPageProps{
		Title:  title,
		Action: action,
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
