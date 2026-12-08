// Package pattern composes components into the repeated shapes of the
// interface: settings pages, form fields, panel headers, empty states, code
// and diff views. Patterns carry no domain concepts; a message card belongs to
// the conversation feature, not here.
package pattern

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"

	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

type FormFieldProps struct {
	Label    string
	Help     string
	Error    string
	Required bool
	Build    func()
}

func FormField(p FormFieldProps) ui.Element {
	t := theme.T()
	col := ui.Column().Style(s.Gap(t.Space.Px6))
	col.Children(func() {
		if p.Label != "" {
			ui.Row().Style(s.Gap(t.Space.Px4), s.Align(s.Center)).Children(func() {
				comp.Text(comp.TextProps{Text: p.Label, Style: t.Text.Label, Color: t.Color.Fg.Muted})
				if p.Required {
					comp.Text(comp.TextProps{Text: "*", Style: t.Text.Label, Color: t.Color.Danger.Fg})
				}
			})
		}
		if p.Build != nil {
			p.Build()
		}
		if p.Error != "" {
			comp.Text(comp.TextProps{Text: p.Error, Style: t.Text.Caption, Color: t.Color.Danger.Fg})
		} else if p.Help != "" {
			comp.Text(comp.TextProps{Text: p.Help, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
	})
	return col
}

// The settings page geometry. Every settings surface uses these values: one
// centered column, one page title, one card per group of rows. A page that
// builds its own frame drifts from the rest, so features call SettingsPage.
const (
	// SettingsPageWidth is the settings column's width, padding included.
	SettingsPageWidth         float32 = 720
	SettingsPagePaddingTop    float32 = 28
	SettingsPagePaddingX      float32 = 32
	SettingsPagePaddingBottom float32 = 56
	// SettingsRowPaddingX is a row's horizontal inset, and how far the divider
	// between rows is inset from the card edge.
	SettingsRowPaddingX float32 = 14
	SettingsRowPaddingY float32 = 11
)

type SettingsPageProps struct {
	// Title is the page title: one per settings section.
	Title string
	// Description is the muted line under the title.
	Description string
	// Action builds trailing controls beside the title.
	Action func()
	// Body draws the sections. Each group is a SettingsSection.
	Body func()
}

// SettingsPage is the frame of every settings page: a scrolling, centered 720
// DIP column holding the title, its description and the sections below.
func SettingsPage(p SettingsPageProps) ui.Element {
	t := theme.T()
	scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill))
	scroll.Children(func() {
		ui.Column().Style(s.Width(s.Percent(100)), s.MaxWidth(SettingsPageWidth), s.Margin(0, s.AutoMargin), s.Padding(SettingsPagePaddingTop, SettingsPagePaddingX, SettingsPagePaddingBottom, SettingsPagePaddingX), s.Gap(t.Space.Px24)).Children(func() {
			header := ui.Row().Style(s.Align(s.Center), s.Gap(t.Space.Px12))
			header.Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px2)).Children(func() {
					comp.Text(comp.TextProps{Text: p.Title, Style: t.Text.PageTitle, Color: t.Color.Fg.Default})
					if p.Description != "" {
						comp.Text(comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
					}
				})
				if p.Action != nil {
					ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(p.Action)
				}
			})
			if p.Body != nil {
				p.Body()
			}
		})
	})
	return scroll
}

// SettingsCard is the surface a settings section draws its rows on. Custom
// content that is not one plain row, such as a preview or an account block,
// uses it so it sits on the same surface as the rows around it.
func SettingsCard(build func()) ui.Element {
	t := theme.T()
	card := ui.Column().Style(s.Background(t.Color.Bg.Surface), s.Radius(t.Radius.Card), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Card), s.Overflow(s.Clip))
	if build != nil {
		card.Children(build)
	}
	return card
}

// SettingsDivider is the inset rule between rows of one card.
//
// It is a row with a horizontal inset on both sides, not FillWidth plus a
// margin: filling the card's width first makes the right margin fall outside
// the card.
func SettingsDivider() ui.Element {
	t := theme.T()
	return ui.Row().Style(s.Height(t.Border.Hairline), s.Width(s.Fill), s.Padding(0, SettingsRowPaddingX)).Children(func() {
		ui.Box().Style(s.Height(t.Border.Hairline), s.Width(s.Fill), s.Background(t.Color.Border.Divider))
	})
}

type SettingsSectionProps struct {
	Title       string
	Description string
	// Action builds a header control, aligned with the row controls.
	Action func()
	Build  func()
}

// SettingsSection is a titled group of settings rows: a small muted label, an
// optional header action, and a card holding the rows.
func SettingsSection(p SettingsSectionProps) ui.Element {
	t := theme.T()
	section := ui.Column().Style(s.Gap(t.Space.Px8))
	section.Children(func() {
		if p.Title != "" || p.Action != nil {
			header := ui.Row().Style(s.Align(s.Center), s.Gap(t.Space.Px12), s.Padding(0, 2))
			header.Children(func() {
				if p.Title != "" {
					comp.Text(comp.TextProps{
						Text: p.Title, Style: t.Text.Caption, Color: t.Color.Fg.Muted,
					}).Style(s.FontSize(11), s.FontWeight(600), s.Grow(1))
				}
				if p.Action != nil {
					p.Action()
				}
			})
		}
		if p.Description != "" {
			comp.Text(comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
		if p.Build != nil {
			SettingsCard(p.Build)
		}
	})
	return section
}

type SettingsRowProps struct {
	Title       string
	Description string
	// Detail builds extra lines under the description: badges, chips, meta.
	Detail  func()
	Control func()
	// Danger tints the title.
	Danger bool
	// Divider draws the inset rule above this row. The second and later rows
	// of a section set it.
	Divider bool
}

// SettingsRow is one setting: title and description on the left, controls on
// the right. It is meant to be built inside a SettingsSection surface.
func SettingsRow(p SettingsRowProps) ui.Element {
	t := theme.T()
	col := ui.Column().Style(s.Width(s.Fill))
	col.Children(func() {
		if p.Divider {
			SettingsDivider()
		}
		row := ui.Row().Style(s.Align(s.Center), s.Gap(t.Space.Px16), s.Padding(SettingsRowPaddingY, SettingsRowPaddingX))
		row.Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px2)).Children(func() {
				color := t.Color.Fg.Default
				if p.Danger {
					color = t.Color.Danger.Fg
				}
				comp.Text(comp.TextProps{Text: p.Title, Style: t.Text.Body, Color: color}).
					Style(s.FontSize(13), s.FontWeight(500))
				if p.Description != "" {
					comp.Text(comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				}
				if p.Detail != nil {
					p.Detail()
				}
			})
			if p.Control != nil {
				ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(p.Control)
			}
		})
	})
	return col
}

type SearchBarProps struct {
	Value       *ui.Signal[string]
	Placeholder string
	// OnClear, when non-nil, shows a clear button while Value is not empty.
	OnClear func()
}

func SearchBar(p SearchBarProps) ui.Element {
	t := theme.T()
	row := ui.Row().Style(s.Align(s.Center), s.Gap(t.Space.Px6), s.Padding(0, t.Space.Px8), s.Height(t.Size.ControlMD), s.Radius(t.Radius.Control), s.Background(t.Color.Bg.Surface), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default))
	row.Children(func() {
		comp.Icon(comp.IconProps{Name: icon.Search, Size: t.Size.IconSM})
		comp.Input(comp.InputProps{Value: p.Value, Placeholder: p.Placeholder, A11yName: p.Placeholder})
		if p.OnClear != nil && p.Value != nil {
			onClear := p.OnClear
			ui.Show(func() bool { return p.Value.Get() != "" }, func() {
				btn := comp.IconButton(comp.IconButtonProps{Icon: icon.Close, Size: comp.SizeSM, A11yName: locales.DsClear(), Variant: comp.Ghost})
				btn.OnClick(onClear)
			})
		}
	})
	return row
}

type PanelHeaderProps struct {
	Title    string
	Subtitle string
	// Actions builds trailing buttons. Use Toolbar to overflow them.
	Actions func()
}

func PanelHeader(p PanelHeaderProps) ui.Element {
	t := theme.T()
	row := ui.Row().Style(s.Align(s.Center), s.Gap(t.Space.Px8), s.Height(40), s.Padding(0, t.Space.Px12))
	row.Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px0)).Children(func() {
			comp.Text(comp.TextProps{Text: p.Title, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default})
			if p.Subtitle != "" {
				comp.Text(comp.TextProps{Text: p.Subtitle, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			}
		})
		if p.Actions != nil {
			p.Actions()
		}
	})
	return row
}

// ToolbarItem is one action in a Toolbar. Callers put the least important
// actions last; those past Max move into the overflow menu.
type ToolbarItem struct {
	Icon     icon.Name
	Label    string
	A11yName string
	Disabled bool
	OnClick  func()
}

type ToolbarProps struct {
	// Build draws the buttons directly, for a toolbar whose contents are not a
	// simple action list.
	Build func()
	// Items and Max give the pattern the actions it can measure. Max <= 0 shows
	// every item.
	Items []ToolbarItem
	Max   int
	// MoreLabel names the overflow button.
	MoreLabel string
}

func Toolbar(p ToolbarProps) ui.Element {
	t := theme.T()
	row := ui.Row().Style(s.Align(s.Center), s.Gap(t.Space.Px2))
	row.Children(func() {
		if p.Build != nil {
			p.Build()
		}
		if len(p.Items) == 0 {
			return
		}
		shown := p.Items
		var overflow []ToolbarItem
		if p.Max > 0 && len(p.Items) > p.Max {
			shown, overflow = p.Items[:p.Max], p.Items[p.Max:]
		}
		for _, item := range shown {
			btn := comp.IconButton(comp.IconButtonProps{
				Icon: item.Icon, Size: comp.SizeSM, Variant: comp.Ghost,
				A11yName: firstNonEmpty(item.A11yName, item.Label),
			})
			if item.Disabled {
				btn = btn.Disabled(true)
			}
			if item.OnClick != nil {
				btn.OnClick(item.OnClick)
			}
		}
		if len(overflow) == 0 {
			return
		}
		label := p.MoreLabel
		if label == "" {
			label = locales.DsMore()
		}
		more := comp.IconButton(comp.IconButtonProps{
			Icon: icon.More, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: label,
		})
		open := ui.NewSignal(false)
		more.OnClick(func() { open.Set(!open.Peek()) })
		ui.PopoverBase(more, open, func(panel ui.Element) {
			panel = comp.MenuPanel(panel, 200)
			panel.Children(func() {
				for _, item := range overflow {
					item := item
					rowEl := ui.ButtonBase().Label(firstNonEmpty(item.A11yName, item.Label))
					onClick := item.OnClick
					comp.MenuRow(rowEl, comp.MenuRowProps{OnClick: func() {
						open.Set(false)
						if onClick != nil {
							onClick()
						}
					}, Build: func() {
						comp.Icon(comp.IconProps{Name: item.Icon, Size: t.Size.IconSM, Color: t.Color.Fg.Muted})
						comp.Text(comp.TextProps{Text: item.Label, Style: t.Text.Body, Color: t.Color.Fg.Default}).Style(s.Grow(1))
					}})
				}
			})
		})
	})
	return row
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// SettingsBlock is a card of custom content: a preview, an account block or a
// list of cards. It uses the same surface, padding and gap as a settings row,
// so custom content lines up with the plain rows beside it.
func SettingsBlock(build func()) ui.Element {
	t := theme.T()
	return SettingsCard(func() {
		ui.Column().Style(s.Padding(SettingsRowPaddingY, SettingsRowPaddingX), s.Gap(t.Space.Px8)).Children(build)
	})
}
