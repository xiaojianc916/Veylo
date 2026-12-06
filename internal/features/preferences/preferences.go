// Package preferences is the settings feature: it declares the keys this build
// supports, generates their pages with workbench/settingsui, and draws the
// custom parts (appearance preview, about) on the design system.
//
// The values live in base/setting: user values in the database, workspace
// overrides only where declared and trusted. The legacy settings page keeps
// the not-yet-migrated sections; the keys here are the source of truth for the
// new surfaces (theme mode, contrast, workspace and notification defaults).
package preferences

import (
	"context"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"poietica/internal/base/db"
	"poietica/internal/base/setting"
	"poietica/internal/contract"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/pattern"
	"poietica/internal/ui/theme"
	"poietica/internal/ui/token"
	"poietica/internal/workbench"
	"poietica/internal/workbench/settingsui"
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
}

// Pages returns the pages this module renders, in display order.
func Pages() []PageInfo {
	return []PageInfo{
		{ID: PageGeneral, Title: "通用", Description: "工作区、确认与通知"},
		{ID: PageAppearance, Title: "外观", Description: "主题、对比度与强调色"},
		{ID: PageAdvanced, Title: "高级", Description: "界面与归档"},
		{ID: PageAbout, Title: "关于", Description: "版本、数据目录与运行时"},
		{ID: PageAgent, Title: "Agent", Description: "循环、提示词与工具上限"},
		{ID: PageMemory, Title: "记忆", Description: "工作区约定与长期记忆"},
		{ID: PagePersona, Title: "个性化", Description: "回答语气与语言"},
		{ID: PageCapabilities, Title: "电脑控制", Description: "电脑操控与浏览器控制"},
		{ID: PageStorage, Title: "存储", Description: "本机数据目录与归档"},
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

// LegacySettings reads the pre-refactor settings store for the one-time
// import. It is removed with the old settings page.
type LegacySettings interface {
	LegacySetting(key string) (string, bool)
}

// Deps are the module's collaborators.
type Deps struct {
	Registry *setting.Registry
	Store    *setting.Store
	Themes   *theme.Resolver
	Version  string
	DataDir  string
	Legacy   LegacySettings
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
			Title:   "主题", Description: "跟随系统，或固定浅色 / 深色。",
			Page: PageAppearance, Group: "主题",
		},
		{
			Key: KeyContrast, Kind: setting.KindString, Default: "system",
			Options: []string{"system", "on", "off"},
			Title:   "对比度", Description: "跟随系统，或强制开启 / 关闭高对比度。",
			Page: PageAppearance, Group: "主题",
		},
		{
			Key: KeyFollowAccent, Kind: setting.KindBool, Default: true,
			Title: "跟随系统强调色", Description: "使用桌面选择的强调色。",
			Page: PageAppearance, Group: "主题",
		},
		{
			Key: KeyWorkspace, Kind: setting.KindString, Default: "",
			Title: "默认工作区", Description: "新对话使用的目录；留空表示未设置。",
			Page: PageGeneral, Group: "工作区",
		},
		{
			Key: KeyConfirmDelete, Kind: setting.KindBool, Default: true,
			Title: "删除前确认", Description: "删除对话或文件前弹出确认。",
			Page: PageGeneral, Group: "安全",
		},
		{
			Key: KeyNotifyDone, Kind: setting.KindBool, Default: true,
			Title: "对话完成时通知", Description: "窗口不在前台时发送系统通知。",
			Page: PageGeneral, Group: "通知",
		},
		{
			Key: KeyNotifySystem, Kind: setting.KindBool, Default: true,
			Title: "启用系统通知", Description: "允许 Poietica 发送通知。",
			Page: PageGeneral, Group: "通知",
		},
		{
			Key: KeyShowArchived, Kind: setting.KindBool, Default: false,
			Title: "在侧栏显示已归档对话", Description: "默认隐藏已归档的会话。",
			Page: PageAdvanced, Group: "界面",
		},
		{
			Key: KeyMaxSteps, Kind: setting.KindInt, Default: 60,
			Title: "安全轮次上限", Description: "一个 Turn 最多的模型调用次数；0 表示不限制。",
			Page: PageAgent, Group: "循环",
		},
		{
			Key: KeyPersonaTone, Kind: setting.KindString, Default: "默认",
			Options: []string{"默认", "简洁", "详细"},
			Title:   "语气", Description: "影响回答的详略与措辞。",
			Page: PagePersona, Group: "回答",
		},
		{
			Key: KeyPersonaLanguage, Kind: setting.KindString, Default: "简体中文",
			Options: []string{"简体中文", "English"},
			Title:   "界面与回答语言", Description: "Agent 默认使用的回答语言。",
			Page: PagePersona, Group: "回答",
		},
		{
			Key: KeyMemoryEnabled, Kind: setting.KindBool, Default: true,
			Title: "启用记忆", Description: "让 agent 在对话之间保留工作区约定。",
			Page: PageMemory, Group: "记忆",
		},
		{
			Key: KeyMemoryConfirm, Kind: setting.KindBool, Default: true,
			Title: "写入前确认", Description: "把新的长期记忆写进工作区前先询问。",
			Page: PageMemory, Group: "记忆",
		},
		{
			Key: KeyComputerUse, Kind: setting.KindBool, Default: false,
			Title: "电脑操控", Description: "让它看屏幕、移动鼠标、敲键盘替你操作这台电脑。",
			Page: PageCapabilities, Group: "能力",
		},
		{
			Key: KeyBrowserControl, Kind: setting.KindBool, Default: true,
			Title: "浏览器控制", Description: "让 agent 用它自带的浏览器打开和操作网页。",
			Page: PageCapabilities, Group: "能力",
		},
	}
	for _, def := range defs {
		if err := m.deps.Registry.Register(def); err != nil {
			return err
		}
	}
	return nil
}

// Start imports the matching legacy values.
func (m *Module) Start(ctx context.Context) error {
	if err := m.SyncLegacy(ctx); err != nil {
		return err
	}
	m.loadCustom(ctx)
	return nil
}

// Stop implements the module contract.
func (m *Module) Stop(context.Context) error { return nil }

// SyncLegacy copies the keys that existed before the refactor, without
// overwriting a value the user already set in the new store.
func (m *Module) SyncLegacy(ctx context.Context) error {
	if m.deps.Legacy == nil {
		return nil
	}
	pairs := [][2]string{
		{KeyTheme, "appearance.theme"},
		{KeyWorkspace, "default_workspace"},
		{KeyConfirmDelete, "confirm.delete"},
		{KeyNotifyDone, "notify.on_complete"},
		{KeyShowArchived, "ui.show_archived"},
	}
	for _, pair := range pairs {
		newKey, oldKey := pair[0], pair[1]
		if _, set, err := m.deps.Store.User(ctx, newKey); err != nil || set {
			continue
		}
		raw, ok := m.deps.Legacy.LegacySetting(oldKey)
		if !ok || raw == "" {
			continue
		}
		def, ok := m.deps.Registry.Lookup(newKey)
		if !ok {
			continue
		}
		value, err := coerceLegacy(def, raw)
		if err != nil {
			continue
		}
		if err := m.deps.Store.SetUser(ctx, newKey, value); err != nil {
			continue // an old value that no longer validates is skipped
		}
	}
	return nil
}

// coerceLegacy converts a legacy string value to the declared kind.
func coerceLegacy(def setting.Definition, raw string) (any, error) {
	switch def.Kind {
	case setting.KindBool:
		return strconv.ParseBool(raw)
	case setting.KindInt:
		return strconv.Atoi(raw)
	default:
		return raw, nil
	}
}

// Contribute registers one settings page per page this module renders.
func (m *Module) Contribute(r *workbench.Registry) {
	for _, page := range Pages() {
		p := page
		_ = r.Add(workbench.Contribution{
			ID: "preferences." + p.ID, Slot: contract.SlotSettingsPage, Key: p.ID,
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
	case PageAppearance:
		return m.appearancePage(c, info)
	case PageAgent:
		return m.agentPage(c, info)
	case PageMemory:
		return m.memoryPage(c, info)
	case PageStorage:
		return m.storagePage(c, info)
	}
	return m.builder.Page(c, id, info.Title, info.Description)
}

// appearancePage draws the preview above the generated rows.
func (m *Module) appearancePage(c *ui.Context, info PageInfo) ui.Element {
	t := theme.T(c)
	col := ui.Column(c).Padding(t.Space.Px24).Gap(t.Space.Px16)
	col.Children(func() {
		comp.Text(c, comp.TextProps{Text: info.Title, Style: t.Text.Heading, Color: t.Color.Fg.Default})
		comp.Text(c, comp.TextProps{Text: info.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		m.preview(c)
		m.builder.Body(c, PageAppearance)
	})
	return col
}

// preview shows a sample card in both appearances of the current theme.
func (m *Module) preview(c *ui.Context) {
	if m.deps.Themes == nil {
		return
	}
	t := theme.T(c)
	row := ui.Row(c).Gap(t.Space.Px12).FillWidth()
	row.Children(func() {
		for _, app := range []struct {
			name string
			app  token.Appearance
		}{{"浅色", token.Light}, {"深色", token.Dark}} {
			app := app
			scope := func() {
				t := theme.T(c)
				card := ui.Column(c).Gap(t.Space.Px4).Padding(t.Space.Px12).Width(240).
					Radius(t.Radius.Card).Background(t.Color.Bg.Canvas).
					Border(t.Border.Default, t.Color.Border.Default)
				card.Children(func() {
					comp.Text(c, comp.TextProps{Text: app.name + "预览", Style: t.Text.Label, Color: t.Color.Fg.Default})
					comp.Text(c, comp.TextProps{Text: "正文、辅助文字与按钮在两种外观下的样子。", Style: t.Text.Caption, Color: t.Color.Fg.Muted})
					ui.Row(c).Gap(t.Space.Px6).Children(func() {
						comp.Button(c, comp.ButtonProps{Label: "主要", Variant: comp.Primary, Size: comp.SizeSM})
						comp.Button(c, comp.ButtonProps{Label: "次要", Variant: comp.Secondary, Size: comp.SizeSM})
					})
				})
			}
			m.deps.Themes.ScopeLocal(c, theme.DefaultThemeID, app.app, scope)
		}
	})
}

// aboutPage shows version, data directory and runtime information.
func (m *Module) aboutPage(c *ui.Context, info PageInfo) ui.Element {
	t := theme.T(c)
	col := ui.Column(c).Padding(t.Space.Px24).Gap(t.Space.Px16)
	col.Children(func() {
		comp.Text(c, comp.TextProps{Text: info.Title, Style: t.Text.Heading, Color: t.Color.Fg.Default})
		comp.Text(c, comp.TextProps{Text: info.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		pattern.KeyValue(c, pattern.KeyValueProps{Rows: []pattern.KeyValueRow{
			{Key: "版本", Value: orDefault(m.deps.Version, "开发构建")},
			{Key: "数据目录", Value: orDefault(m.deps.DataDir, "—")},
			{Key: "运行时", Value: runtime.Version() + " · " + runtime.GOOS + "/" + runtime.GOARCH},
			{Key: "界面", Value: "MyGo Native UI"},
		}})
		pattern.Banner(c, pattern.BannerProps{
			Title: "迁移进行中",
			Text:  "通用、外观、高级与关于已由新设置模块渲染；模型、插件、技能等页面仍由旧设置页提供，迁移完成后一并替换。",
			Tone:  comp.RoleInfo,
		})
	})
	return col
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
