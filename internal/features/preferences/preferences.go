// Package preferences is the settings feature: it declares the keys this build
// supports, generates their pages with workbench/settingsui, and draws the
// custom parts (about, the agent and memory editors). Values live in
// base/setting; the keys here are the source of truth for the settings pages.
package preferences

import (
	"context"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"veylo/internal/base/db"
	"veylo/internal/base/setting"
	"veylo/internal/contract"
	"veylo/internal/kit/errs"
	"veylo/internal/locales"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench"
	"veylo/internal/workbench/settingsui"
)

const (
	KeyTheme        = "appearance.theme"
	KeyLightTheme   = "appearance.light_theme"
	KeyDarkTheme    = "appearance.dark_theme"
	KeyContrast     = "appearance.contrast"
	KeyFollowAccent = "appearance.follow_accent"
	KeyZoom         = "appearance.zoom"

	KeyWorkspace = "general.default_workspace"
	// KeyDefaultMode is the posture a new conversation starts with. It is
	// written by the composer's mode menu and read when the home page opens.
	KeyDefaultMode   = "general.default_mode"
	KeyConfirmDelete = "general.confirm_delete"
	KeyNotifyDone    = "notifications.on_complete"
	KeyNotifySystem  = "notifications.system"
	KeyShowArchived  = "advanced.show_archived"
	KeySlotPrefs     = "advanced.slot_preferences"
	KeyShortcuts     = "general.shortcuts"

	KeyMaxSteps        = "agent.max_steps"
	KeyCompactMicro    = "agent.compact_micro"
	KeyCompactSummary  = "agent.compact_summary"
	KeyAgentRules      = "agent.rules"
	KeyAgentHooks      = "agent.hooks"
	KeySystemPrompt    = "agent.system_prompt"
	KeyPersonaTone     = "agent.persona_tone"
	KeyPersonaLanguage = "agent.persona_language"
	KeyMemoryEnabled   = "agent.memory_enabled"
	KeyMemoryConfirm   = "agent.memory_confirm"
	KeyMemoryNotes     = "agent.memory_notes"
	KeyComputerUse     = "capabilities.computer_use"
	KeyBrowserControl  = "capabilities.browser_control"

	// KeyHiddenModels is written by the models page's switches, not by a
	// generated settings row; it never belongs to a preferences page.
	KeyHiddenModels = "models.hidden"
)

// The persona enums store stable IDs, not copy: the agent prompt is written in
// English and the labels are localized separately.
const (
	ToneDefault  = "default"
	ToneConcise  = "concise"
	ToneDetailed = "detailed"

	LangChinese = "zh-Hans"
	LangEnglish = "en"
)

const (
	PageGeneral      = "general"
	PageAppearance   = "appearance"
	PageAdvanced     = "advanced"
	PageAbout        = "about"
	PageShortcuts    = "shortcuts"
	PageAgent        = "agent"
	PageMemory       = "memory"
	PagePersona      = "persona"
	PageCapabilities = "capabilities"
	PageStorage      = "storage"
)

type PageInfo struct {
	ID    string
	Title string
	// Icon, Group and Rank place the page in the settings navigation; the page
	// slot's owner draws them.
	Icon  string
	Group string
	Rank  int
}

// Pages returns the pages this module renders, in display order.
func Pages() []PageInfo {
	return []PageInfo{
		{ID: PageGeneral, Title: locales.PrefPageGeneralTitle(),
			Icon: "settings", Group: contract.GroupSettingsApp, Rank: 10},
		{ID: PageAppearance, Title: locales.PrefPageAppearanceTitle(),
			Icon: "sun", Group: contract.GroupSettingsApp, Rank: 20},
		{ID: PageAgent, Title: "Veylo",
			Icon: "terminal", Group: contract.GroupSettingsApp, Rank: 30},
		{ID: PageMemory, Title: locales.PrefPageMemoryTitle(),
			Icon: "brain", Group: contract.GroupSettingsApp, Rank: 40},
		{ID: PagePersona, Title: locales.PrefPagePersonaTitle(),
			Icon: "wand", Group: contract.GroupSettingsApp, Rank: 50},
		{ID: PageCapabilities, Title: locales.PrefPageCapabilitiesTitle(),
			Icon: "monitor", Group: contract.GroupSettingsExtensions, Rank: 50},
		{ID: PageStorage, Title: locales.PrefPageStorageTitle(),
			Icon: "hard-drive", Group: contract.GroupSettingsSystem, Rank: 30},
		{ID: PageAbout, Title: locales.PrefPageAboutTitle(),
			Icon: "info", Group: contract.GroupSettingsSystem, Rank: 40},
	}
}

func Handles(page string) bool {
	for _, p := range Pages() {
		if p.ID == page {
			return true
		}
	}
	return false
}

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

type Module struct {
	deps    Deps
	builder *settingsui.Builder

	// systemPrompt and memoryNotes are the text areas' caller-owned values;
	// the pages bind them, so typing needs no rebuild.
	systemPrompt    *ui.Signal[string]
	memoryNotes     *ui.Signal[string]
	pageMessageText string
}

// New returns the module. Call Register before the registry freezes.
func New(deps Deps) *Module {
	return &Module{
		deps:         deps,
		systemPrompt: ui.NewSignal(""),
		memoryNotes:  ui.NewSignal(""),
	}
}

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
			Key: KeyLightTheme, Kind: setting.KindString, Default: theme.DefaultThemeID,
			Options: themeOptions(m.deps.Themes), Title: locales.PrefLightThemeTitle(),
			Description: locales.PrefLightThemeDesc(), Page: PageAppearance, Group: locales.PrefGroupTheme(),
		},
		{
			Key: KeyDarkTheme, Kind: setting.KindString, Default: theme.DefaultThemeID,
			Options: themeOptions(m.deps.Themes), Title: locales.PrefDarkThemeTitle(),
			Description: locales.PrefDarkThemeDesc(), Page: PageAppearance, Group: locales.PrefGroupTheme(),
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
			Key: KeyZoom, Kind: setting.KindFloat, Default: 1.0,
			Validate: func(v any) error {
				f, ok := v.(float64)
				if !ok || f < 0.8 || f > 1.5 {
					return errs.Newf(errs.ErrInvalid, "zoom must be between 0.8 and 1.5")
				}
				return nil
			},
			Title: locales.PrefZoomTitle(), Description: locales.PrefZoomDesc(),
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
			Key: KeyShortcuts, Kind: setting.KindJSON, Default: map[string]any{},
			Title: locales.PrefShortcutsTitle(), Description: locales.PrefShortcutsDesc(),
			Page: PageShortcuts,
		},
		{
			Key: KeyDefaultMode, Kind: setting.KindString, Default: string(contract.ModeAsk),
			Options: []string{
				string(contract.ModeAsk), string(contract.ModeAutoEdit),
				string(contract.ModeAuto), string(contract.ModePlan),
			},
			OptionLabels: map[string]string{
				string(contract.ModeAsk):      locales.PrefModeAsk(),
				string(contract.ModeAutoEdit): locales.PrefModeAutoEdit(),
				string(contract.ModeAuto):     locales.PrefModeAuto(),
				string(contract.ModePlan):     locales.PrefModePlan(),
			},
			Title:       locales.PrefApprovalModeTitle(),
			Description: locales.PrefApprovalModeDesc(),
			Page:        PageGeneral, Group: locales.PrefGroupSafety(),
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
			Key: KeySlotPrefs, Kind: setting.KindJSON, Default: map[string]any{},
			Title: locales.PrefSlotPrefsTitle(), Description: locales.PrefSlotPrefsDesc(),
			Page: PageAdvanced, Group: locales.PrefGroupInterface(),
		},
		{
			Key: KeyMaxSteps, Kind: setting.KindInt, Default: 100,
			Title: locales.PrefMaxStepsTitle(), Description: locales.PrefMaxStepsDesc(),
			Page: PageAgent, Group: locales.PrefGroupLoop(),
		},
		{
			Key: KeyCompactMicro, Kind: setting.KindFloat, Default: 0.70,
			Title: locales.PrefCompactMicroTitle(), Description: locales.PrefCompactMicroDesc(),
			Page: PageAgent, Group: locales.PrefGroupLoop(),
		},
		{
			Key: KeyCompactSummary, Kind: setting.KindFloat, Default: 0.85,
			Title: locales.PrefCompactSummaryTitle(), Description: locales.PrefCompactSummaryDesc(),
			Page: PageAgent, Group: locales.PrefGroupLoop(),
		},
		{
			Key: KeyAgentRules, Kind: setting.KindJSON, Default: []any{},
			Restricted: true, Tighten: TightenRules,
			Title: locales.PrefRulesTitle(), Description: locales.PrefRulesDesc(),
			Page: PageAgent, Group: locales.PrefGroupSecurity(),
		},
		{
			Key: KeyAgentHooks, Kind: setting.KindJSON, Default: []any{},
			Restricted: true, Tighten: TightenHooks,
			Title: locales.PrefHooksTitle(), Description: locales.PrefHooksDesc(),
			Page: PageAgent, Group: locales.PrefGroupSecurity(),
		},
		{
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
		{
			Key: KeyHiddenModels, Kind: setting.KindStringList, Default: []string{},
			Title: locales.PrefModelHiddenTitle(), Description: locales.PrefModelHiddenDesc(),
			Page: "providers",
		},
	}
	for _, def := range defs {
		if err := m.deps.Registry.Register(def); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) Start(ctx context.Context) error {
	m.loadCustom(ctx)
	return nil
}

func (m *Module) Stop(context.Context) error { return nil }

func (m *Module) Contribute(r *workbench.Registry) {
	for _, page := range Pages() {
		p := page
		_ = r.Add(workbench.Contribution{
			ID: "preferences." + p.ID, Slot: contract.SlotSettingsPage, Key: p.ID,
			Title: p.Title, Icon: p.Icon, Group: p.Group, Rank: p.Rank,
			Source: workbench.Builtin,
			Render: func(sc workbench.SlotContext) ui.Element {
				return m.Page(p.ID)
			},
		})
	}
}

func (m *Module) Page(id string) ui.Element {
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
		return m.aboutPage(info)
	case PageAgent:
		return m.agentPage(info)
	case PageMemory:
		return m.memoryPage(info)
	case PageStorage:
		return m.storagePage(info)
	}
	return m.builder.Page(id, info.Title)
}

func (m *Module) aboutPage(info PageInfo) ui.Element {
	return m.pageFrame(info, func() {
		pattern.SettingsSection(pattern.SettingsSectionProps{
			Title: locales.PrefBuildInfo(),
			Build: func() {
				pattern.KeyValue(pattern.KeyValueProps{Rows: []pattern.KeyValueRow{
					{Key: locales.PrefVersion(), Value: orDefault(m.deps.Version, locales.PrefDevBuild())},
					{Key: locales.PrefDataDir(), Value: orDefault(m.deps.DataDir, "—")},
					{Key: locales.PrefRuntime(), Value: runtime.Version() + " · " + runtime.GOOS + "/" + runtime.GOARCH},
					{Key: locales.PrefInterface(), Value: "MyGo Native UI"},
				}})
			},
		})
	})
}

// pageFrame is pattern.SettingsPage so every preference page measures like the
// bundled pages.
func (m *Module) pageFrame(info PageInfo, body func()) ui.Element {
	return pattern.SettingsPage(pattern.SettingsPageProps{
		Title: info.Title,
		Body:  body,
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

// themeOptions lists the installed theme IDs for the picker. The built-in one
// is always present because the resolver falls back to it.
func themeOptions(resolver *theme.Resolver) []string {
	out := []string{theme.DefaultThemeID}
	if resolver == nil {
		return out
	}
	for _, info := range resolver.Registry().List() {
		if info.ID != theme.DefaultThemeID {
			out = append(out, info.ID)
		}
	}
	return out
}
