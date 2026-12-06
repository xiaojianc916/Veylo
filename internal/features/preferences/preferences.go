// Package preferences is the settings feature: it declares the keys this build
// supports, generates their pages with workbench/settingsui, and draws the
// custom parts (about, the agent and memory editors) on the design system.
//
// The values live in base/setting: user values in the database, workspace
// overrides only where declared and trusted. The keys here are the source of
// truth for the settings pages (theme, workspace, notifications, agent limits
// and the custom text areas).
package preferences

import (
	"context"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"veylo/internal/base/db"
	"veylo/internal/base/setting"
	"veylo/internal/contract"
	"veylo/internal/locales"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench"
	"veylo/internal/workbench/settingsui"
)

// Setting keys owned by this module.
const (
	KeyTheme        = "appearance.theme"
	KeyContrast     = "appearance.contrast"
	KeyFollowAccent = "appearance.follow_accent"

	KeyWorkspace     = "general.default_workspace"
	KeyConfirmDelete = "general.confirm_delete"
	KeyNotifyDone    = "notifications.on_complete"
	KeyNotifySystem  = "notifications.system"
	KeyShowArchived  = "advanced.show_archived"

	KeyMaxSteps        = "agent.max_steps"
	KeySystemPrompt    = "agent.system_prompt"
	KeyPersonaTone     = "agent.persona_tone"
	KeyPersonaLanguage = "agent.persona_language"
	KeyMemoryEnabled   = "agent.memory_enabled"
	KeyMemoryConfirm   = "agent.memory_confirm"
	KeyMemoryNotes     = "agent.memory_notes"
	KeyComputerUse     = "capabilities.computer_use"
	KeyBrowserControl  = "capabilities.browser_control"
)

// The persona enums store stable IDs, not copy: the agent prompt is written in
// English in code (plan §3.11) and the labels are localized separately.
const (
	ToneDefault  = "default"
	ToneConcise  = "concise"
	ToneDetailed = "detailed"

	LangChinese = "zh-Hans"
	LangEnglish = "en"
)

// Page IDs contributed to the settings page slot.
const (
	PageGeneral      = "general"
	PageAppearance   = "appearance"
	PageAdvanced     = "advanced"
	PageAbout        = "about"
	PageAgent        = "agent"
	PageMemory       = "memory"
	PagePersona      = "persona"
	PageCapabilities = "capabilities"
	PageStorage      = "storage"
)

// PageInfo describes one settings page for navigation.
type PageInfo struct {
	ID          string
	Title       string
	Description string
	// Icon, Group and Rank place the page in the settings navigation; the page
	// slot's owner draws them.
	Icon  string
	Group string
	Rank  int
}

// Pages returns the pages this module renders, in display order.
func Pages() []PageInfo {
	return []PageInfo{
		{ID: PageGeneral, Title: locales.PrefPageGeneralTitle(), Description: locales.PrefPageGeneralDesc(),
			Icon: "settings", Group: contract.GroupSettingsApp, Rank: 10},
		{ID: PageAppearance, Title: locales.PrefPageAppearanceTitle(), Description: locales.PrefPageAppearanceDesc(),
			Icon: "sparkles", Group: contract.GroupSettingsApp, Rank: 20},
		{ID: PageAgent, Title: "Veylo", Description: locales.PrefPageAgentDesc(),
			Icon: "terminal", Group: contract.GroupSettingsApp, Rank: 30},
		{ID: PageMemory, Title: locales.PrefPageMemoryTitle(), Description: locales.PrefPageMemoryDesc(),
			Icon: "brain", Group: contract.GroupSettingsApp, Rank: 40},
		{ID: PagePersona, Title: locales.PrefPagePersonaTitle(), Description: locales.PrefPagePersonaDesc(),
			Icon: "wand", Group: contract.GroupSettingsApp, Rank: 50},
		{ID: PageCapabilities, Title: locales.PrefPageCapabilitiesTitle(), Description: locales.PrefPageCapabilitiesDesc(),
			Icon: "monitor", Group: contract.GroupSettingsExtensions, Rank: 50},
		{ID: PageStorage, Title: locales.PrefPageStorageTitle(), Description: locales.PrefPageStorageDesc(),
			Icon: "folder", Group: contract.GroupSettingsSystem, Rank: 30},
		{ID: PageAbout, Title: locales.PrefPageAboutTitle(), Description: locales.PrefPageAboutDesc(),
			Icon: "message", Group: contract.GroupSettingsSystem, Rank: 40},
	}
}

// Handles reports whether this module renders a settings page.
func Handles(page string) bool {
	for _, p := range Pages() {
		if p.ID == page {
			return true
		}
	}
	return false
}

// Deps are the module's collaborators.
type Deps struct {
	Registry *setting.Registry
	Store    *setting.Store
	Themes   *theme.Resolver
	Version  string
	DataDir  string
	// Workspace supplies workspace overrides; nil means user scope only.
	Workspace func() setting.Workspace
	// OnChanged runs after a value is stored, so the app can apply it.
	OnChanged func(key string)
}

// Module owns the settings definitions and their pages.
type Module struct {
	deps    Deps
	builder *settingsui.Builder

	systemPrompt    string
	memoryNotes     string
	pageMessageText string
}

// New returns the module. Call Register before the registry freezes.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

// Name implements the module contract.
func (m *Module) Name() string { return "preferences" }

// Migrations is empty: base/setting owns the settings tables.
func (m *Module) Migrations() []db.Migration { return nil }

// Register declares this build's keys. It must run before Registry.Freeze.
func (m *Module) Register() error {
	defs := []setting.Definition{
		{
			Key: KeyTheme, Kind: setting.KindString, Default: "system",
			Options: []string{"system", "light", "dark"},
			OptionLabels: map[string]string{
				"system": locales.PrefOptionSystem(), "light": locales.PrefOptionLight(), "dark": locales.PrefOptionDark(),
			},
			Title: locales.PrefThemeTitle(), Description: locales.PrefThemeDesc(),
			Page: PageAppearance, Group: locales.PrefGroupTheme(),
		},
		{
			Key: KeyContrast, Kind: setting.KindString, Default: "system",
			Options: []string{"system", "on", "off"},
			OptionLabels: map[string]string{
				"system": locales.PrefOptionSystem(), "on": locales.PrefOptionOn(), "off": locales.PrefOptionOff(),
			},
			Title: locales.PrefContrastTitle(), Description: locales.PrefContrastDesc(),
			Page: PageAppearance, Group: locales.PrefGroupTheme(),
		},
		{
			Key: KeyFollowAccent, Kind: setting.KindBool, Default: true,
			Title: locales.PrefFollowAccentTitle(), Description: locales.PrefFollowAccentDesc(),
			Page: PageAppearance, Group: locales.PrefGroupTheme(),
		},
		{
			Key: KeyWorkspace, Kind: setting.KindString, Default: "",
			Title: locales.PrefWorkspaceTitle(), Description: locales.PrefWorkspaceDesc(),
			Page: PageGeneral, Group: locales.PrefGroupWorkspace(),
		},
		{
			Key: KeyConfirmDelete, Kind: setting.KindBool, Default: true,
			Title: locales.PrefConfirmDeleteTitle(), Description: locales.PrefConfirmDeleteDesc(),
			Page: PageGeneral, Group: locales.PrefGroupSafety(),
		},
		{
			Key: KeyNotifyDone, Kind: setting.KindBool, Default: true,
			Title: locales.PrefNotifyDoneTitle(), Description: locales.PrefNotifyDoneDesc(),
			Page: PageGeneral, Group: locales.PrefGroupNotify(),
		},
		{
			Key: KeyNotifySystem, Kind: setting.KindBool, Default: true,
			Title: locales.PrefNotifySystemTitle(), Description: locales.PrefNotifySystemDesc(),
			Page: PageGeneral, Group: locales.PrefGroupNotify(),
		},
		{
			Key: KeyShowArchived, Kind: setting.KindBool, Default: false,
			Title: locales.PrefShowArchivedTitle(), Description: locales.PrefShowArchivedDesc(),
			Page: PageAdvanced, Group: locales.PrefGroupInterface(),
		},
		{
			Key: KeyMaxSteps, Kind: setting.KindInt, Default: 60,
			Title: locales.PrefMaxStepsTitle(), Description: locales.PrefMaxStepsDesc(),
			Page: PageAgent, Group: locales.PrefGroupLoop(),
		},
		{
			// The stored values are stable IDs; only their labels are localized.
			Key: KeyPersonaTone, Kind: setting.KindString, Default: ToneDefault,
			Options: []string{ToneDefault, ToneConcise, ToneDetailed},
			OptionLabels: map[string]string{
				ToneDefault: locales.PrefToneDefault(), ToneConcise: locales.PrefToneConcise(),
				ToneDetailed: locales.PrefToneDetailed(),
			},
			Title: locales.PrefToneTitle(), Description: locales.PrefToneDesc(),
			Page: PagePersona, Group: locales.PrefGroupAnswer(),
		},
		{
			Key: KeyPersonaLanguage, Kind: setting.KindString, Default: LangChinese,
			Options: []string{LangChinese, LangEnglish},
			OptionLabels: map[string]string{
				LangChinese: locales.PrefLangChinese(), LangEnglish: locales.PrefLangEnglish(),
			},
			Title: locales.PrefLanguageTitle(), Description: locales.PrefLanguageDesc(),
			Page: PagePersona, Group: locales.PrefGroupAnswer(),
		},
		{
			Key: KeyMemoryEnabled, Kind: setting.KindBool, Default: true,
			Title: locales.PrefMemoryEnabledTitle(), Description: locales.PrefMemoryEnabledDesc(),
			Page: PageMemory, Group: locales.PrefGroupMemory(),
		},
		{
			Key: KeyMemoryConfirm, Kind: setting.KindBool, Default: true,
			Title: locales.PrefMemoryConfirmTitle(), Description: locales.PrefMemoryConfirmDesc(),
			Page: PageMemory, Group: locales.PrefGroupMemory(),
		},
		{
			Key: KeyComputerUse, Kind: setting.KindBool, Default: false,
			Title: locales.PrefComputerUseTitle(), Description: locales.PrefComputerUseDesc(),
			Page: PageCapabilities, Group: locales.PrefGroupCapabilities(),
		},
		{
			Key: KeyBrowserControl, Kind: setting.KindBool, Default: true,
			Title: locales.PrefBrowserControlTitle(), Description: locales.PrefBrowserControlDesc(),
			Page: PageCapabilities, Group: locales.PrefGroupCapabilities(),
		},
	}
	for _, def := range defs {
		if err := m.deps.Registry.Register(def); err != nil {
			return err
		}
	}
	return nil
}

// Start loads the values that use a text area.
func (m *Module) Start(ctx context.Context) error {
	m.loadCustom(ctx)
	return nil
}

// Stop implements the module contract.
func (m *Module) Stop(context.Context) error { return nil }

// Contribute registers one settings page per page this module renders.
func (m *Module) Contribute(r *workbench.Registry) {
	for _, page := range Pages() {
		p := page
		_ = r.Add(workbench.Contribution{
			ID: "preferences." + p.ID, Slot: contract.SlotSettingsPage, Key: p.ID,
			Title: p.Title, Icon: p.Icon, Group: p.Group, Rank: p.Rank,
			Source: workbench.Builtin,
			Render: func(c *ui.Context, sc workbench.SlotContext) ui.Element {
				return m.Page(c, p.ID)
			},
		})
	}
}

// Page renders one settings page.
func (m *Module) Page(c *ui.Context, id string) ui.Element {
	if m.builder == nil {
		m.builder = &settingsui.Builder{
			Registry: m.deps.Registry, Store: m.deps.Store,
			State: settingsui.NewState(), Workspace: m.deps.Workspace,
			OnChanged: m.deps.OnChanged,
		}
	}
	info := PageInfo{ID: id}
	for _, page := range Pages() {
		if page.ID == id {
			info = page
		}
	}
	switch id {
	case PageAbout:
		return m.aboutPage(c, info)
	case PageAgent:
		return m.agentPage(c, info)
	case PageMemory:
		return m.memoryPage(c, info)
	case PageStorage:
		return m.storagePage(c, info)
	}
	return m.builder.Page(c, id, info.Title, info.Description)
}

// aboutPage shows version, data directory and runtime information.
func (m *Module) aboutPage(c *ui.Context, info PageInfo) ui.Element {
	return m.pageFrame(c, info, func() {
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: locales.PrefBuildInfo(),
			Build: func() {
				pattern.KeyValue(c, pattern.KeyValueProps{Rows: []pattern.KeyValueRow{
					{Key: locales.PrefVersion(), Value: orDefault(m.deps.Version, locales.PrefDevBuild())},
					{Key: locales.PrefDataDir(), Value: orDefault(m.deps.DataDir, "—")},
					{Key: locales.PrefRuntime(), Value: runtime.Version() + " · " + runtime.GOOS + "/" + runtime.GOARCH},
					{Key: locales.PrefInterface(), Value: "MyGo Native UI"},
				}})
			},
		})
	})
}

// pageFrame is the settings page geometry: the one centered column, its title,
// optional description and the page body. It is pattern.SettingsPage so every
// preference page measures like the bundled pages.
func (m *Module) pageFrame(c *ui.Context, info PageInfo, body func()) ui.Element {
	return pattern.SettingsPage(c, pattern.SettingsPageProps{
		Title:       info.Title,
		Description: info.Description,
		Body:        body,
	})
}

func orDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// Appearance returns the theme mode, contrast mode and accent preference.
func (m *Module) Appearance(ctx context.Context) (mode, contrast string, followAccent bool, err error) {
	ws := setting.Workspace{}
	if m.deps.Workspace != nil {
		ws = m.deps.Workspace()
	}
	mode = "system"
	contrast = "system"
	followAccent = true
	if v, err := setting.GetString(ctx, m.deps.Store, ws, KeyTheme); err == nil && v != "" {
		mode = v
	}
	if v, err := setting.GetString(ctx, m.deps.Store, ws, KeyContrast); err == nil && v != "" {
		contrast = v
	}
	if v, err := setting.GetBool(ctx, m.deps.Store, ws, KeyFollowAccent); err == nil {
		followAccent = v
	}
	return mode, contrast, followAccent, nil
}
