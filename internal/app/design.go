package app

import (
	"embed"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"poietica/internal/domain"
)

//go:embed assets/icon.png
var assetsFS embed.FS

var appIcon = func() *ui.Bitmap {
	data, err := assetsFS.ReadFile("assets/icon.png")
	if err != nil {
		return nil
	}
	bmp, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil
	}
	return bmp
}()

// palette holds the Poietica design tokens resolved for one theme. The
// values come from packages/design-system/src/tokens (light.css, dark.css,
// assistant.css); they are kept here as one visual source of truth for the
// Native UI rewrite.
type palette struct {
	Dark bool

	Ground        ui.Color // --ui-background: the main content card
	Chrome        ui.Color // --ui-chrome / --ui-sidebar (#f3f3f3, #202020)
	Sidebar       ui.Color
	SidebarAccent ui.Color
	Card          ui.Color // --ui-card
	CardBorder    ui.Color // --ui-card-frame
	Sunken        ui.Color // --ui-sunken: user bubbles, shelves
	Border        ui.Color // --ui-divider / input frames
	BorderSubtle  ui.Color
	Divider       ui.Color

	Text             ui.Color
	TextMuted        ui.Color
	TextSubtle       ui.Color
	Input            ui.Color
	InputBorder      ui.Color
	InputBorderHover ui.Color

	// ComposerBorder is --cp-edge (9% ink), not --ui-input-border.
	// InputHover is --cp-input-hover, the hover face of the composer pills;
	// Hover is --cp-hover, the 6% ink on the project/branch shelf.
	// Shelf is --cp-shelf, Placeholder is --cp-placeholder (40% ink), and
	// AccentIdle is --cp-accent-idle, the disabled submit face.
	ComposerBorder ui.Color
	InputHover     ui.Color
	Hover          ui.Color
	Shelf          ui.Color
	Placeholder    ui.Color
	AccentIdle     ui.Color
	ModelInk       ui.Color
	// Model selector card tokens (--cp-model-*): the trigger's two inks, the
	// band page's level blue/name/quiet inks and the rail's face/fill.
	ModelBandInk   ui.Color
	ModelLevelInk  ui.Color
	ModelNameInk   ui.Color
	ModelQuietInk  ui.Color
	ModelRailFace  ui.Color
	ModelRailFill  ui.Color
	ModelThumbEdge ui.Color
	ModelThumbLift ui.Color
	Menu           ui.Color
	MenuHover      ui.Color
	MenuBorder     ui.Color // --ui-menu-border: menu card frame
	MenuShadow     ui.Color // --ui-shadow-md under menu cards
	Launcher       ui.Color // --ui-launcher: dock launcher buttons
	LauncherHover  ui.Color
	DockTabActive  ui.Color // auxiliary-dock-tab active surface, fixed #262626
	DockRule       ui.Color // --ui-dock-rule: hairline under dock pane headers

	Accent       ui.Color
	AccentHover  ui.Color
	AccentText   ui.Color
	Secondary    ui.Color
	ControlHover ui.Color

	Danger    ui.Color
	Warning   ui.Color
	Success   ui.Color
	Link      ui.Color
	Selection ui.Color
	Scrollbar ui.Color

	InlineCode ui.Color
	CodeBlock  ui.Color
	Drawer     ui.Color

	Lift [2]struct {
		X, Y, Blur, Spread float32
		C                  ui.Color
	}
	WindowText ui.Color
	CloseHover ui.Color
}

func paletteFor(dark bool) *palette {
	if dark {
		return &palette{
			Dark:             true,
			Ground:           ui.Hex("#181818"),
			Chrome:           ui.Hex("#202020"),
			Sidebar:          ui.Hex("#202020"),
			SidebarAccent:    ui.Hex("#313131"),
			Card:             ui.Hex("#232323"),
			CardBorder:       ui.Hex("#2a2a2a"),
			Sunken:           ui.Hex("#242424"),
			Border:           ui.RGBA(255, 255, 255, 0.16),
			BorderSubtle:     ui.Hex("#1d1d1d"),
			Divider:          ui.RGBA(255, 255, 255, 0.16),
			Text:             ui.Hex("#c3c3c3"),
			TextMuted:        ui.RGBA(255, 255, 255, 0.65),
			TextSubtle:       ui.RGBA(255, 255, 255, 0.55),
			Input:            ui.Hex("#2a2a2a"),
			InputBorder:      ui.Hex("#414141"),
			InputBorderHover: ui.Hex("#4d4d4d"),
			ComposerBorder:   ui.RGBA(195, 195, 195, 0.09),
			InputHover:       ui.Hex("#3b3b3b"),
			Hover:            ui.RGBA(195, 195, 195, 0.06),
			Shelf:            ui.Hex("#1f1f1f"),
			Placeholder:      ui.RGBA(195, 195, 195, 0.40),
			AccentIdle:       ui.Hex("#202020").Mix(ui.Hex("#5e9fe8"), 0.35),
			ModelInk:         ui.RGBA(255, 255, 255, 0.72),
			ModelBandInk:     ui.RGBA(255, 255, 255, 0.42),
			ModelLevelInk:    ui.Hex("#339cff"),
			ModelNameInk:     ui.RGBA(255, 255, 255, 0.58),
			ModelQuietInk:    ui.RGBA(255, 255, 255, 0.46),
			ModelRailFace:    ui.RGBA(255, 255, 255, 0.14),
			ModelRailFill:    ui.Hex("#339cff"),
			ModelThumbEdge:   ui.RGBA(0, 0, 0, 0.08),
			ModelThumbLift:   ui.RGBA(0, 0, 0, 0.14),
			Menu:             ui.Hex("#2b2b2b"),
			MenuHover:        ui.Hex("#363636"),
			MenuBorder:       ui.Hex("#414141"),
			MenuShadow:       ui.RGBA(0, 0, 0, 0.32),
			Launcher:         ui.Hex("#1f1f1f"),
			LauncherHover:    ui.Hex("#2a2a2a"),
			DockTabActive:    ui.Hex("#262626"),
			DockRule:         ui.RGBA(255, 255, 255, 0.10),
			Accent:           ui.Hex("#5e9fe8"),
			AccentHover:      ui.Hex("#7ab2ee"),
			AccentText:       ui.Hex("#111111"),
			Secondary:        ui.Hex("#30302f"),
			ControlHover:     ui.Hex("#383836"),
			Danger:           ui.Hex("#e97366"),
			Warning:          ui.Oklch(0.78, 0.14, 75),
			Success:          ui.Oklch(0.72, 0.14, 145),
			Link:             ui.Hex("#7aaee6"),
			Selection:        ui.Hex("#384c5e"),
			Scrollbar:        ui.Hex("#2b2b2b"),
			InlineCode:       ui.Hex("#2e2e2e"),
			CodeBlock:        ui.Hex("#1e1e1e"),
			Lift: [2]struct {
				X, Y, Blur, Spread float32
				C                  ui.Color
			}{
				{0, 2, 4, 0, ui.RGBA(0, 0, 0, 0.40)},
				{0, 8, 16, -8, ui.RGBA(0, 0, 0, 0.60)},
			},
			WindowText: ui.Hex("#c3c3c3"),
			CloseHover: ui.Hex("#c42b1c"),
		}
	}
	return &palette{
		Ground:           ui.Hex("#ffffff"),
		Chrome:           ui.Hex("#f3f3f3"),
		Sidebar:          ui.Hex("#f3f3f3"),
		SidebarAccent:    ui.Hex("#e7e8e8"),
		Card:             ui.Hex("#ffffff"),
		CardBorder:       ui.Hex("#ededed"),
		Sunken:           ui.Hex("#f4f4f4"),
		Border:           ui.Hex("#e0e0e0"),
		BorderSubtle:     ui.Hex("#f8f8f8"),
		Divider:          ui.Hex("#e0e0e0"),
		Text:             ui.Hex("#2b2b2a"),
		TextMuted:        ui.Hex("#6b6a67"),
		TextSubtle:       ui.RGBA(43, 43, 42, 0.55),
		Input:            ui.Hex("#ffffff"),
		InputBorder:      ui.Hex("#e6e6e6"),
		InputBorderHover: ui.Hex("#d9d9d9"),
		ComposerBorder:   ui.RGBA(43, 42, 42, 0.09),
		InputHover:       ui.Hex("#f2f2f3"),
		Hover:            ui.RGBA(43, 42, 42, 0.06),
		Shelf:            ui.Hex("#f4f4f4"),
		Placeholder:      ui.RGBA(43, 42, 42, 0.40),
		AccentIdle:       ui.Hex("#ffffff").Mix(ui.Oklch(0.55, 0.19, 255), 0.35),
		ModelInk:         ui.Hex("#61666b"),
		ModelBandInk:     ui.Hex("#adb2b8"),
		ModelLevelInk:    ui.Hex("#339cff"),
		ModelNameInk:     ui.Hex("#6a6b6d"),
		ModelQuietInk:    ui.Hex("#8d8e8f"),
		ModelRailFace:    ui.Hex("#e8e7e8"),
		ModelRailFill:    ui.Hex("#339cff"),
		ModelThumbEdge:   ui.RGBA(0, 0, 0, 0.08),
		ModelThumbLift:   ui.RGBA(0, 0, 0, 0.14),
		Menu:             ui.Hex("#ffffff"),
		MenuHover:        ui.Hex("#f0f0f0"),
		MenuBorder:       ui.Hex("#e6e6e6"),
		MenuShadow:       ui.RGBA(0, 0, 0, 0.12),
		Launcher:         ui.Hex("#f2f3f3"),
		LauncherHover:    ui.Hex("#e8e8e8"),
		DockTabActive:    ui.Hex("#262626"),
		DockRule:         ui.Hex("#ededed"),
		Accent:           ui.Oklch(0.55, 0.19, 255),
		AccentHover:      ui.Oklch(0.50, 0.19, 255),
		AccentText:       ui.Hex("#fcfcfc"),
		Secondary:        ui.Hex("#f1f1ef"),
		ControlHover:     ui.Hex("#e8e8e8"),
		Danger:           ui.Oklch(0.56, 0.22, 28),
		Warning:          ui.Oklch(0.72, 0.16, 75),
		Success:          ui.Oklch(0.57, 0.16, 145),
		Link:             ui.Hex("#2e82d2"),
		Selection:        ui.Hex("#c1e1ff"),
		Scrollbar:        ui.Hex("#e5e5e5"),
		InlineCode:       ui.Hex("#e9eaea"),
		CodeBlock:        ui.Hex("#f7f7f7"),
		Lift: [2]struct {
			X, Y, Blur, Spread float32
			C                  ui.Color
		}{
			{0, 2, 4, 0, ui.RGBA(43, 43, 42, 0.04)},
			{0, 8, 16, -8, ui.RGBA(43, 43, 42, 0.10)},
		},
		WindowText: ui.Hex("#2b2b2a"),
		CloseHover: ui.Hex("#c42b1c"),
	}
}

func (a *App) style(c *ui.Context) *palette { return paletteFor(c.Theme().Dark) }

func poeticaTheme(p *palette) *ui.Theme {
	t := ui.LightTheme()
	if p.Dark {
		t = ui.DarkTheme()
	}
	t.Dark = p.Dark
	t.Background = p.Ground
	t.Surface = p.Card
	t.SurfaceHover = p.MenuHover
	t.SurfacePressed = p.SidebarAccent
	t.Border = p.Border
	t.Text = p.Text
	t.TextMuted = p.TextMuted
	t.Accent = p.Accent
	t.AccentHover = p.AccentHover
	t.AccentPressed = p.Accent
	t.AccentText = p.AccentText
	t.InactiveAccent = p.Accent
	t.Danger = p.Danger
	t.Warning = p.Warning
	t.Success = p.Success
	t.Selection = p.Selection
	t.Focus = p.Accent
	t.FocusRingWidth = 2
	t.FocusRingOffset = 2
	t.Inverse = p.Text
	t.InverseText = p.Ground
	t.Scrollbar = p.Scrollbar
	t.ScrollbarWidth = 5
	t.Radius = 8
	t.Spacing = 4
	t.FontSize = 14
	if runtime.GOOS == "windows" {
		t.Font = "Segoe UI"
	}
	return t
}

func markdownTheme(p *palette) *markdown.Theme {
	return &markdown.Theme{
		FontSize:       16,
		LineHeight:     1.625,
		CodeFont:       "Consolas",
		CodeLineHeight: 1.5,
		Text:           p.Text,
		Muted:          p.TextMuted,
		Link:           p.Link,
		Strong:         p.Text,
		StrongWeight:   600,
		LinkWeight:     500,
		Code:           p.Text,
		CodeBackground: p.InlineCode,
		CodeSize:       0.875,
		InlineCodeSize: 0.9,
		BlockSpacing:   0.7,
		ItemSpacing:    0.25,
		ListIndent:     1.6,
		Headings: [6]markdown.HeadingStyle{
			{Size: 1.5, Weight: 600, Top: 1.2, Bottom: 0.6},
			{Size: 1.3, Weight: 600, Top: 1.1, Bottom: 0.5},
			{Size: 1.15, Weight: 600, Top: 1.0, Bottom: 0.5},
			{Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4},
			{Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4},
			{Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4},
		},
		QuoteBar:            p.Border,
		QuoteText:           p.TextMuted,
		QuoteBarWidth:       3,
		Rule:                p.BorderSubtle,
		CodeBlockBackground: p.CodeBlock,
		CodeBlockBorder:     p.BorderSubtle,
		CodeBlockRadius:     8,
		CodeBlockPadding:    0.85,
		TableBorder:         p.Border,
		TableHeader:         p.Sunken,
		Mark:                p.Selection,
		Checkbox:            p.Accent,
	}
}

// --- components -------------------------------------------------------------

type buttonVariant int

const (
	buttonGhost buttonVariant = iota
	buttonSecondary
	buttonPrimary
	buttonDanger
)

// pButton is Poietica's compact push button.
func pButton(c *ui.Context, label, iconName string, variant buttonVariant, onClick func()) ui.Element {
	p := paletteFor(c.Theme().Dark)
	h := float32(32)
	font := float32(14)
	textColor := p.Text
	bg := ui.Transparent
	radius := float32(8)
	switch variant {
	case buttonPrimary:
		bg = p.Accent
		textColor = p.AccentText
	case buttonSecondary:
		bg = p.Secondary
	case buttonDanger:
		bg = p.Sunken
		textColor = p.Danger
	}
	b := ui.ButtonBase(c).Height(h).Radius(radius).Padding(0, 12).Gap(6).
		AlignItems(ui.Center).AlignSelf(ui.Start).Label(label)
	switch {
	case b.Hovered() && variant == buttonGhost:
		b.Background(p.ControlHover)
	case b.Hovered() && variant == buttonPrimary:
		b.Background(p.AccentHover)
	case b.Hovered() && variant == buttonSecondary:
		b.Background(p.ControlHover)
	case bg != ui.Transparent:
		b.Background(bg)
	}
	if b.IsDisabled() {
		b.Opacity(0.45)
	}
	b.Children(func() {
		if iconName != "" {
			ui.Icon(c, icon(iconName)).FontSize(15).TextColor(textColor)
		}
		ui.Text(c, label).FontSize(font).TextColor(textColor)
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// pIconButton is a 28/32 DIP square control, as Poietica's sidebar and
// titlebar icon buttons.
func pIconButton(c *ui.Context, iconName, label string, size float32, active bool, onClick func()) ui.Element {
	p := paletteFor(c.Theme().Dark)
	b := ui.ButtonBase(c).Size(size, size).Radius(7).Center().Label(label)
	if active || b.Hovered() {
		b.Background(p.SidebarAccent)
	}
	color := p.TextMuted
	if active || b.Hovered() {
		color = p.Text
	}
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(16).TextColor(color)
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// pText renders body text at one of Poietica's semantic sizes.
func pText(c *ui.Context, s string, size float32, color ui.Color) ui.Element {
	e := ui.Text(c, s).FontSize(size)
	if color != (ui.Color{}) {
		e.TextColor(color)
	}
	return e
}

func (a *App) pMuted(c *ui.Context, s string) ui.Element {
	p := a.style(c)
	return ui.Text(c, s).FontSize(12).TextColor(p.TextMuted)
}

// pInput is a Poietica text field: 32 high, 8 radius, 1px frame that darkens
// on hover and takes the focus color while editing.
func (a *App) pInput(c *ui.Context, value *string, placeholder, label string) ui.Element {
	p := a.style(c)
	e := ui.TextInputBase(c, value).Height(32).Radius(8).Padding(0, 10).FontSize(14)
	e.Background(p.Input)
	border := p.InputBorder
	if e.Focused() {
		border = p.Accent
	} else if e.Hovered() {
		border = p.InputBorderHover
	}
	e.Border(1, border)
	e.Placeholder(placeholder)
	if label != "" {
		e.Label(label)
	}
	return e
}

func (a *App) pIconButton(c *ui.Context, iconName, label string, size float32, active bool, onClick func()) ui.Element {
	return pIconButton(c, iconName, label, size, active, onClick)
}

func (a *App) pChipButton(c *ui.Context, label, iconName string, active bool, onClick func()) ui.Element {
	return pChipButton(c, label, iconName, active, onClick)
}

func (a *App) pTextArea(c *ui.Context, value *string, minLines, maxLines int, placeholder, label string) ui.Element {
	p := a.style(c)
	e := ui.TextAreaBase(c, value).Lines(minLines, maxLines).FontSize(14).
		Padding(10, 12).Radius(12).Background(p.Input).Border(1, p.InputBorder)
	if e.Focused() {
		e.BorderColor(p.Accent)
	} else if e.Hovered() {
		e.BorderColor(p.InputBorderHover)
	}
	e.Placeholder(placeholder)
	if label != "" {
		e.Label(label)
	}
	return e
}

// pCard is a Poietica settings/content card: card face, 1px frame, 12 radius.
func (a *App) pCard(c *ui.Context, padding float32, fn func()) ui.Element {
	p := a.style(c)
	card := ui.Column(c).Background(p.Card).Radius(12).Padding(padding).
		Border(1, p.CardBorder).Gap(10)
	card.Children(fn)
	return card
}

// pDivider is the internal card rule, lighter than a region divider.
func (a *App) pDivider(c *ui.Context) ui.Element {
	p := a.style(c)
	return ui.Box(c).Height(1).FillWidth().Background(p.BorderSubtle)
}

// pBadge is the small 10px capsule Poietica uses for metadata.
func pBadge(c *ui.Context, label string, color ui.Color) ui.Element {
	e := ui.Text(c, label).FontSize(10).TextColor(color)
	e.Padding(1, 6).Radius(999).Background(ui.RGBA(128, 128, 128, 0.12))
	return e
}

// pChipButton is a 28-high pill used above the composer and in settings rows.
func pChipButton(c *ui.Context, label, iconName string, active bool, onClick func()) ui.Element {
	p := paletteFor(c.Theme().Dark)
	b := ui.ButtonBase(c).Height(26).Radius(999).Padding(0, 10, 0, 6).Gap(6).
		AlignItems(ui.Center).AlignSelf(ui.Start).Label(label)
	if b.Hovered() || active {
		b.Background(p.Hover)
	}
	color := p.TextMuted
	if active || b.Hovered() {
		color = p.Text
	}
	b.Children(func() {
		if iconName != "" {
			ui.Icon(c, icon(iconName)).FontSize(14).TextColor(color)
		}
		ui.Text(c, label).FontSize(12).TextColor(color).SingleLine()
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// pMenuChip is a chip opening a native menu, for model/approval/mode choices.
func (a *App) pMenuChip(c *ui.Context, label string, build func(m *ui.Menu)) ui.Element {
	return ui.MenuButton(c, label, build).Height(28).Radius(999).Padding(0, 9).FontSize(12).AlignSelf(ui.Start)
}

// pSendButton is the 32 DIP circular submit control. Disabled it takes
// --cp-accent-idle and drops its shadows; enabled it carries the inset top
// highlight and the 1px accent glow from composer-frame.css.
func (a *App) pSendButton(c *ui.Context, disabled bool, iconName, label string, onClick func()) ui.Element {
	p := a.style(c)
	b := ui.ButtonBase(c).Size(32, 32).Radius(999).Center().Label(label)
	if disabled {
		b.Background(p.AccentIdle)
	} else {
		if b.Hovered() {
			b.Background(p.AccentHover)
		} else {
			b.Background(p.Accent)
		}
		b.InsetShadow(0, 1, 0, 0, p.AccentText.Alpha(0.28))
		b.Shadow(0, 1, 2, 0, p.Accent.Alpha(0.32))
	}
	color := p.AccentText
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(16).TextColor(color)
	})
	if onClick != nil && !disabled {
		b.OnClick(onClick)
	}
	return b
}

// pNavRow is a 32 DIP sidebar navigation row.
func (a *App) pNavRow(c *ui.Context, label, iconName string, active bool, onClick func()) ui.Element {
	p := a.style(c)
	b := ui.ButtonBase(c).Height(32).FillWidth().Radius(10).Padding(0, 8).Gap(8).
		AlignItems(ui.Center).Label(label)
	if active || b.Hovered() {
		b.Background(p.SidebarAccent)
	}
	color := p.TextMuted
	if active || b.Hovered() {
		color = p.Text
	}
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(16).TextColor(color)
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(color).Grow(1).SingleLine()
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// pRoundIconButton is the 26 DIP circular "+" control in the composer
// (.assistant-plus: --cp-pill square, --cp-input-hover on hover).
func (a *App) pRoundIconButton(c *ui.Context, iconName, label string, onClick func()) ui.Element {
	p := a.style(c)
	b := ui.ButtonBase(c).Size(26, 26).Radius(999).Center().Label(label)
	color := p.TextMuted
	if b.Hovered() {
		b.Background(p.InputHover)
		color = p.Text
	}
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(16).TextColor(color)
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

type postureOption struct {
	mode   domain.ApprovalMode
	label  string
	detail string
	icon   string
	alert  bool
}

func postureOptions() []postureOption {
	return []postureOption{
		{domain.ApprovalBuild, "请求批准", "写文件与执行命令前先问我", "hand", false},
		{domain.ApprovalEdit, "帮我批准", "工作区编辑自动放行，其余仍要确认", "shield-check", false},
		{domain.ApprovalYolo, "完全访问", "不问任何批准，完全访问（不可撤销）", "shield-alert", true},
		{domain.ApprovalPlan, "计划模式", "只读探查并给出计划，批准后再动手", "sparkles", false},
		{domain.ApprovalGuarded, "保护模式", "普通操作放行，危险命令仍要确认", "shield", false},
	}
}

func postureOf(mode domain.ApprovalMode) postureOption {
	for _, option := range postureOptions() {
		if option.mode == mode {
			return option
		}
	}
	return postureOptions()[0]
}

const postureAlertInk = "#e46620"

// pPostureChip is Poietica's approval posture pill. It shows the glyph and
// short name; the popover lists every posture with a detail line.
func (a *App) pPostureChip(c *ui.Context, value *domain.ApprovalMode, set func(domain.ApprovalMode)) ui.Element {
	p := a.style(c)
	option := postureOf(*value)
	ink := p.TextMuted
	if option.alert {
		ink = ui.Hex(postureAlertInk)
	}
	chip := ui.ButtonBase(c).Height(26).Radius(999).Padding(0, 10, 0, 6).Gap(6).
		AlignItems(ui.Center).Label("批准方式")
	if chip.Hovered() || a.postureOpen {
		chip.Background(p.InputHover)
	}
	chip.Children(func() {
		ui.Icon(c, icon(option.icon)).FontSize(16).TextColor(ink)
		ui.Text(c, option.label).FontSize(13).TextColor(ink).SingleLine()
	})
	chip.OnClick(func() { a.postureOpen = !a.postureOpen })
	panel := ui.PopoverBase(c, chip, &a.postureOpen, func(panel ui.Element) {
		// control/menu's card: 8 radius, --ui-menu-border frame, 4 padding,
		// --ui-shadow-md. The permission menu is 21rem wide.
		panel.Background(p.Menu).Radius(8).Border(1, p.MenuBorder).Padding(4).
			Width(336).Shadow(0, 4, 12, 0, p.MenuShadow)
		panel.Children(func() {
			for _, opt := range postureOptions() {
				opt := opt
				row := ui.ButtonBase(c).Height(44).FillWidth().Radius(6).Padding(4, 8).Gap(8).
					AlignItems(ui.Center).Label(opt.label)
				if row.Hovered() {
					row.Background(p.MenuHover)
				}
				row.Children(func() {
					rowInk := p.Text
					if opt.alert {
						rowInk = ui.Hex(postureAlertInk)
					}
					ui.Icon(c, icon(opt.icon)).FontSize(16).TextColor(rowInk)
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, opt.label).FontSize(14).TextColor(rowInk)
						ui.Text(c, opt.detail).FontSize(12).TextColor(p.TextSubtle)
					})
					if opt.mode == *value {
						ui.Icon(c, icon("check")).FontSize(16).TextColor(p.Text)
					}
				})
				row.OnClick(func() {
					*value = opt.mode
					a.postureOpen = false
					if set != nil {
						set(opt.mode)
					}
				})
			}
		})
	})
	_ = panel
	return chip
}

// pModelChip shows the model that will answer, in Poietica's two-pane
// selector: the band page (.assistant-model-select__band-pane) with the level
// name, the model name and the effort rail, and the list page with one 29 DIP
// row per model in a 224 DIP card, ten rows at most.
func (a *App) pModelChip(c *ui.Context, threadID string) ui.Element {
	p := a.style(c)
	if len(a.profiles) == 0 {
		return pChipButton(c, "添加模型", "sparkles", false, func() {
			a.router.Push("/settings/providers")
		})
	}
	currentID := a.activeProfile.ID
	picked := a.homeEffort
	if threadID != "" {
		if t, err := a.store.GetThread(threadID); err == nil {
			if t.ProfileID != "" {
				currentID = t.ProfileID
			}
			picked = t.Effort
		}
	}
	current := a.activeProfile
	for _, profile := range a.profiles {
		if profile.ID == currentID {
			current = profile
			break
		}
	}
	label := modelLabel(current)
	if label == "" {
		label = "模型"
	}
	effort := effectiveEffort(current, picked)
	band := effortLabel(effort)

	setEffort := func(next string) {
		if threadID != "" {
			a.updateThreadByID(threadID, func(t *domain.Thread) { t.Effort = next })
			return
		}
		a.homeEffort = next
	}

	chip := ui.ButtonBase(c).Height(28).Radius(999).Padding(0, 8).Gap(8).
		AlignItems(ui.Center).Label("模型")
	if chip.Hovered() || a.modelOpen {
		chip.Background(p.InputHover)
	}
	chip.Children(func() {
		ui.Text(c, label).FontSize(14).TextColor(p.ModelInk).SingleLine()
		if band != "" {
			ui.Text(c, band).FontSize(14).TextColor(p.ModelBandInk).SingleLine()
		}
	})
	chip.OnClick(func() {
		if !a.modelOpen {
			a.modelPane = "list"
			if len(current.Efforts) > 0 {
				a.modelPane = "band"
			}
		}
		a.modelOpen = !a.modelOpen
	})
	ui.PopoverBase(c, chip, &a.modelOpen, func(panel ui.Element) {
		// align="end": the card's right edge lines up with the chip's.
		panel.AttachTo(chip, ui.AnchorBottomEnd, ui.AnchorTopEnd)
		panel.Background(p.Menu).Radius(8).Border(1, p.MenuBorder).Padding(4).
			Width(224).Shadow(0, 4, 12, 0, p.MenuShadow)
		panel.Children(func() {
			if a.modelPane == "band" && len(current.Efforts) > 0 {
				a.modelBandPane(c, p, current, effort, label, setEffort, func() {
					a.modelPane = "list"
				})
				return
			}
			isCurrent := func(profile domain.Profile) bool { return profile.ID == currentID }
			row := func(profile domain.Profile) {
				rowLabel := modelLabel(profile)
				item := ui.ButtonBase(c).Height(29).FillWidth().Radius(6).Padding(0, 8).Gap(8).
					AlignItems(ui.Center).Label(rowLabel)
				if item.Hovered() {
					item.Background(p.MenuHover)
				}
				item.Children(func() {
					ui.Text(c, rowLabel).FontSize(14).TextColor(p.Text).Grow(1).SingleLine()
					if isCurrent(profile) {
						ui.Icon(c, icon("check")).FontSize(16).TextColor(p.Text)
					}
				})
				item.OnClick(func() {
					if threadID != "" {
						a.updateThreadByID(threadID, func(t *domain.Thread) {
							t.ProfileID = profile.ID
							if !profile.SupportsEffort(t.Effort) {
								t.Effort = ""
							}
						})
					} else {
						_ = a.store.SetActiveProfile(profile.ID)
						if !profile.SupportsEffort(a.homeEffort) {
							a.homeEffort = ""
						}
						a.ReloadProfiles()
					}
					a.modelOpen = false
				})
			}
			// Ten rows is the card's ceiling; the rest scroll in place
			// (--cp-model-list-rows * --cp-model-item-row + 12).
			list := ui.Scroll(c).FillWidth().MaxHeight(302).Scrollbars(false)
			list.Children(func() {
				ui.Column(c).FillWidth().Padding(6, 0).Children(func() {
					for _, profile := range a.profiles {
						row(profile)
					}
				})
			})
			ui.Box(c).Height(1).FillWidth().Background(p.MenuBorder).Margin(4, 0)
			manage := ui.ButtonBase(c).Height(28).FillWidth().Radius(6).Padding(0, 8).
				AlignItems(ui.Center).Label("管理模型")
			if manage.Hovered() {
				manage.Background(p.MenuHover)
			}
			manage.Children(func() {
				ui.Text(c, "管理模型…").FontSize(14).TextColor(p.TextMuted).Grow(1)
			})
			manage.OnClick(func() {
				a.modelOpen = false
				a.router.Push("/settings/providers")
			})
			// Escape in the list page goes back to the band page rather
			// than closing the card, as Poietica's dropdown does.
			if len(current.Efforts) > 0 && panel.OverlayShortcut(0, ui.KeyEscape) {
				a.modelPane = "band"
			}
		})
	})
	return chip
}

// modelBandPane is the band page: a centred two-line header (level in the
// selector blue above the model name) over the discrete effort rail. The
// header opens the model list.
func (a *App) modelBandPane(c *ui.Context, p *palette, profile domain.Profile, effort, label string, setEffort func(string), openList func()) {
	ui.Column(c).FillWidth().Padding(8, 8, 12, 8).Gap(12).Children(func() {
		head := ui.ButtonBase(c).FillWidth().Radius(10).Padding(4, 6).Label("模型档位")
		if head.Hovered() {
			head.Background(p.MenuHover)
		}
		head.Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(2).Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Text(c, effortLabel(effort)).FontSize(15).FontWeight(600).
						TextColor(p.ModelLevelInk)
					ui.Icon(c, icon("chevron-right")).FontSize(14).TextColor(p.ModelQuietInk)
				})
				ui.Text(c, label).FontSize(12).TextColor(p.ModelNameInk).SingleLine()
			})
		})
		head.OnClick(openList)
		a.modelRail(c, p, profile, effort, setEffort)
	})
}

// modelRail is the effort rail: a 24 DIP track with one 4 DIP stop per level,
// a white 28 DIP thumb and the fill up to the thumb. Clicking or dragging the
// track picks the nearest stop. Its width is the card's 224 less the card's
// 4+4 padding and the pane's 8+8 (--cp-model-panel 224, rail 200).
func (a *App) modelRail(c *ui.Context, p *palette, profile domain.Profile, effort string, setEffort func(string)) {
	const width, thumb, pad = float32(200), float32(28), float32(14)
	levels := profile.Efforts
	count := len(levels)
	at := 0
	for i, level := range levels {
		if level == effort {
			at = i
			break
		}
	}
	offset := func(i int) float32 {
		if count <= 1 {
			return width - pad
		}
		return pad + float32(i)*(width-2*pad)/float32(count-1)
	}
	track := ui.Box(c).Height(24).FillWidth().Radius(999).
		Background(p.ModelRailFace).Cursor(ui.CursorPointer)
	// Clicking and dragging pick a stop; Dragged asks for frames while
	// the press moves, PointerPosition says where it is.
	if _, _, dragging := track.Dragged(); dragging || track.Pressed() {
		if x, _, ok := track.PointerPosition(); ok {
			step := 0
			if count > 1 {
				step = int((x-pad)/((width-2*pad)/float32(count-1)) + 0.5)
			}
			step = max(0, min(step, count-1))
			if levels[step] != effort {
				setEffort(levels[step])
			}
		}
	}
	track.Children(func() {
		ui.Box(c).Absolute().Left(0).Top(0).Height(24).Width(offset(at)).
			Radius(999).Background(p.ModelRailFill)
		for i := range levels {
			dot := ui.Box(c).Size(4, 4).Radius(999).Absolute().
				Left(offset(i) - 2).Top(10)
			if i <= at {
				dot.Background(ui.RGBA(255, 255, 255, 0.30))
			} else {
				dot.Background(p.Text.Alpha(0.26))
			}
		}
		ui.Box(c).Size(thumb, thumb).Radius(999).Absolute().
			Left(offset(at)-thumb/2).Top(-(thumb-24)/2).
			Background(ui.Hex("#ffffff")).Border(1, p.ModelThumbEdge).
			Shadow(0, 1, 3, 0, p.ModelThumbLift)
	})
}

// effectiveEffort is the level the composer shows and sends for profile: the
// picked one while the model knows it, else the model's default, else the
// deepest level it offers.
func effectiveEffort(profile domain.Profile, picked string) string {
	if picked != "" && profile.SupportsEffort(picked) {
		return picked
	}
	if profile.SupportsEffort(profile.DefaultEffort) {
		return profile.DefaultEffort
	}
	if n := len(profile.Efforts); n > 0 {
		return profile.Efforts[n-1]
	}
	return ""
}

// homeEffortFor is the level the home composer shows and the thread it
// creates records, so the sent request matches what the rail displayed.
func (a *App) homeEffortFor(profile domain.Profile) string {
	return effectiveEffort(profile, a.homeEffort)
}

// effortLabel is the level's display name ("max" -> "Max").
func effortLabel(effort string) string {
	switch effort {
	case "":
		return ""
	case "xhigh":
		return "X-High"
	}
	runes := []rune(effort)
	return strings.ToUpper(string(runes[0])) + string(runes[1:])
}

// modelLabel is the name the picker shows, as Poietica's model choices do:
// the profile's own name without the provider prefix it was registered under
// ("WorkBuddy · DeepSeek-V4.1-Flash" -> "DeepSeek-V4.1-Flash").
func modelLabel(profile domain.Profile) string {
	name := strings.TrimSpace(profile.Name)
	if i := strings.LastIndex(name, " · "); i >= 0 {
		if rest := strings.TrimSpace(name[i+len(" · "):]); rest != "" {
			return rest
		}
	}
	if name == "" {
		return profile.Model
	}
	return name
}
