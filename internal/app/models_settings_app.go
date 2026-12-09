package app

import (
	"context"
	"slices"
	"sort"
	"strings"

	"veylo/internal/base/setting"
	"veylo/internal/features/models"
	modelsettings "veylo/internal/features/models/settings"
	"veylo/internal/features/preferences"
	"veylo/internal/kit/id"
	"veylo/internal/locales"
	"veylo/internal/ui/theme"
)

// prepareModelsSettingsPage fills the providers and roles models from the
// models module's cache. It writes signals, so tick runs it, not the view.
func (a *App) prepareModelsSettingsPage() {
	if a.models == nil {
		return
	}
	m := &a.modelState.Model
	m.Profiles.Set(a.modelState.Profiles)
	m.ActiveID.Set(a.modelState.ActiveID)
	m.Roles.Set(a.modelState.Roles)
	if !slices.Equal(m.Hidden.Peek(), a.modelState.Hidden) {
		m.Hidden.Set(a.modelState.Hidden)
	}
	m.OnNew = a.openModelForm
	m.OnEdit = a.editModelForm
	m.OnDelete = a.deleteModel
	m.OnSetMain = a.setMainModel
	m.OnSetRole = a.setModelRole
	m.OnSave = a.saveModelForm
	m.OnCancel = func() { m.FormOpen.Set(false) }
	m.OnDismiss = func() { m.Error.Set(""); m.Message.Set("") }
	m.OnRefresh = a.refreshModelsPage
	m.OnToggle = a.setModelVisible
	m.OnAddToProvider = a.openModelFormFor
}

// renderModelsSettingsPage draws the providers and roles pages from the models
// module's cache.
func (a *App) renderModelsSettingsPage(section string) bool {
	if a.models == nil || !modelsettings.Handles(section) {
		return false
	}
	m := &a.modelState.Model
	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs())
		theme.PushScope(res)
		defer theme.PopScope()
	}
	m.Page(section)
	return true
}

func (a *App) openModelForm() {
	m := &a.modelState.Model
	m.FormOpen.Set(true)
	m.Form.SetValues(modelsettings.FormValues{
		Family: "openai-chat", ContextWindow: "128000", MaxOutput: "4096", Temperature: "0.7",
	})
	m.Error.Set("")
	m.Message.Set("")
}

// openModelFormFor adds a model beside the provider's existing ones: the same
// endpoint, family and name prefix, so the group keeps its identity.
func (a *App) openModelFormFor(provider string) {
	m := &a.modelState.Model
	m.FormOpen.Set(true)
	values := modelsettings.FormValues{
		Name:   provider + " · ",
		Family: "openai-chat", ContextWindow: "128000", MaxOutput: "4096", Temperature: "0.7",
	}
	for _, profile := range a.modelState.Profiles {
		if modelsettings.ProviderOf(profile) != provider {
			continue
		}
		values.Family = profile.Family
		values.BaseURL = profile.BaseURL
		break
	}
	m.Form.SetValues(values)
	m.Error.Set("")
	m.Message.Set("")
}

// refreshModelsPage rereads the profiles from the module, which is what the
// page's refresh control asks for.
func (a *App) refreshModelsPage() {
	a.reloadModels()
	a.invalidate()
}

// reloadHiddenModels caches the switch list the composer's picker filters by.
func (a *App) reloadHiddenModels() {
	a.modelState.Hidden = nil
	if a.settingsStore == nil {
		return
	}
	v, err := a.settingsStore.Effective(context.Background(), setting.Workspace{}, preferences.KeyHiddenModels)
	if err != nil {
		return
	}
	if list, ok := v.([]string); ok {
		a.modelState.Hidden = list
	}
}

// setModelVisible writes one model's place in the picker: hidden means the
// composer leaves it out, while the stored list stays sorted so the same set
// always serializes the same way.
func (a *App) setModelVisible(id string, visible bool) {
	hidden := make([]string, 0, len(a.modelState.Hidden)+1)
	for _, existing := range a.modelState.Hidden {
		if existing != id {
			hidden = append(hidden, existing)
		}
	}
	if !visible {
		hidden = append(hidden, id)
		sort.Strings(hidden)
	}
	if a.settingsStore != nil {
		if err := a.settingsStore.SetUser(context.Background(), preferences.KeyHiddenModels, hidden); err != nil {
			a.modelState.Model.Error.Set(err.Error())
			a.invalidate()
			return
		}
	}
	a.modelState.Hidden = hidden
	m := &a.modelState.Model
	m.Hidden.Set(hidden)
	if a.chat.View.Models != nil {
		a.chat.View.Models.Set(a.modelOptions())
	}
	a.invalidate()
}

func (a *App) editModelForm(profileID string) {
	for _, profile := range a.modelState.Profiles {
		if profile.ID != profileID {
			continue
		}
		m := &a.modelState.Model
		m.FormOpen.Set(true)
		m.Form.SetValues(modelsettings.FormValues{
			ID: profile.ID, Name: profile.Name, Family: profile.Family, BaseURL: profile.BaseURL,
			Model: profile.Model, ContextWindow: itoa(profile.ContextWindow),
			MaxOutput: itoa(profile.MaxOutput), Temperature: ftoa(profile.Temperature),
			SchemaDialect: profile.Caps.SchemaDialect,
		})
		m.Error.Set("")
		m.Message.Set("")
		return
	}
}

func (a *App) saveModelForm(form modelsettings.FormValues) {
	profile, err := modelsettings.ParseForm(form)
	if err != nil {
		a.modelState.Model.Error.Set(err.Error())
		return
	}
	if strings.TrimSpace(profile.Name) == "" || strings.TrimSpace(profile.Model) == "" {
		a.modelState.Model.Error.Set(locales.WbModelNameRequired())
		return
	}
	if profile.ID == "" {
		profile.ID = string(id.New())
	} else {
		// Editing keeps the capability, price and reasoning metadata.
		for _, existing := range a.modelState.Profiles {
			if existing.ID == profile.ID {
				profile.Caps = existing.Caps
				profile.Caps.SchemaDialect = form.SchemaDialect
				profile.Pricing = existing.Pricing
				profile.ReasoningLevels = existing.ReasoningLevels
				profile.DefaultReasoning = existing.DefaultReasoning
				profile.SecretRef = existing.SecretRef
			}
		}
	}
	go func() {
		err := a.models.Save(context.Background(), profile)
		if err == nil && strings.TrimSpace(form.APIKey) != "" {
			err = a.models.SetAPIKey(context.Background(), profile.ID, strings.TrimSpace(form.APIKey))
		}
		a.uiPost(func() {
			if err != nil {
				a.modelState.Model.Error.Set(err.Error())
				a.invalidate()
				return
			}
			a.modelState.Model.FormOpen.Set(false)
			a.modelState.Model.Message.Set(locales.WbModelSaved())
			a.modelState.Model.Error.Set("")
			a.reloadModels()
			a.invalidate()
		})
	}()
}

func (a *App) deleteModel(profileID string) {
	go func() {
		err := a.models.Delete(context.Background(), profileID)
		a.uiPost(func() {
			if err != nil {
				a.modelState.Model.Error.Set(err.Error())
			} else {
				a.modelState.Model.Message.Set(locales.WbModelDeleted())
				a.reloadModels()
			}
			a.invalidate()
		})
	}()
}

func (a *App) setMainModel(profileID string) {
	go func() {
		err := a.models.SetActive(context.Background(), profileID)
		a.uiPost(func() {
			if err != nil {
				a.modelState.Model.Error.Set(err.Error())
			}
			a.reloadModels()
			a.invalidate()
		})
	}()
}

func (a *App) setModelRole(role models.Role, profileID string) {
	go func() {
		err := a.models.SetRole(context.Background(), role, profileID)
		a.uiPost(func() {
			if err != nil {
				a.modelState.Model.Error.Set(err.Error())
			}
			a.reloadModels()
			a.invalidate()
		})
	}()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func ftoa(v float64) string {
	whole := int(v)
	frac := int((v - float64(whole)) * 10)
	if frac == 0 {
		return itoa(whole)
	}
	return itoa(whole) + "." + itoa(frac)
}
