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

const (
	SettingsPageWidth         float32 = 720
	SettingsPagePaddingTop    float32 = 28
	SettingsPagePaddingX      float32 = 32
	SettingsPagePaddingBottom float32 = 56
	SettingsRowPaddingX       float32 = 14
	SettingsRowPaddingY       float32 = 11
)

type SettingsPageProps struct {
	Title  string
	Action func()
	Body   func()
}

func SettingsPage(p SettingsPageProps) ui.Element {
	t := theme.T()
	scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill))
	scroll.Children(func() {
		ui.Column().Style(s.Width(s.Percent(100)), s.MaxWidth(SettingsPageWidth), s.Margin(0, s.AutoMargin), s.Padding(SettingsPagePaddingTop, SettingsPagePaddingX, SettingsPagePaddingBottom, SettingsPagePaddingX), s.Gap(t.Space.Px24)).Children(func() {
			header := ui.Row().Style(s.Align(s.Center), s.Gap(t.Space.Px12))
			header.Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px2)).Children(func() {
					comp.Text(comp.TextProps{Text: p.Title, Style: t.Text.PageTitle, Color: t.Color.Fg.Default})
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

func SettingsCard(build func()) ui.Element {
	t := theme.T()
	card := ui.Column().Style(s.Background(t.Color.Bg.Surface), s.Radius(t.Radius.Card), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Card), s.Overflow(s.Clip))
	if build != nil {
		card.Children(build)
	}
	return card
}

func SettingsDivider() ui.Element {
	t := theme.T()
	return ui.Row().Style(s.Height(t.Border.Hairline), s.Width(s.Fill), s.Padding(0, SettingsRowPaddingX)).Children(func() {
		ui.Box().Style(s.Height(t.Border.Hairline), s.Width(s.Fill), s.Background(t.Color.Border.Divider))
	})
}

type SettingsSectionProps struct {
	Title       string
	Description string
	Action      func()
	Build       func()
}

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
	Detail      func()
	Control     func()
	Danger      bool
	Divider     bool
}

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
	OnClear     func()
}

func SearchBar(p SearchBarProps) ui.Element {
	t := theme.T()
	row := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space.Px6), s.Padding(0, t.Space.Px8), s.Height(t.Size.ControlMD), s.Radius(t.Radius.Control), s.Background(t.Color.Bg.Surface), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default))
	row.Children(func() {
		comp.Icon(comp.IconProps{Name: icon.Search, Size: t.Size.IconSM})
		comp.Input(comp.InputProps{Value: p.Value, Placeholder: p.Placeholder, A11yName: p.Placeholder}).Style(s.Grow(1))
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
	Actions  func()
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

type ToolbarItem struct {
	Icon     icon.Name
	Label    string
	A11yName string
	Disabled bool
	OnClick  func()
}

type ToolbarProps struct {
	Build     func()
	Items     []ToolbarItem
	Max       int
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

func SettingsBlock(build func()) ui.Element {
	t := theme.T()
	return SettingsCard(func() {
		ui.Column().Style(s.Padding(SettingsRowPaddingY, SettingsRowPaddingX), s.Gap(t.Space.Px8)).Children(build)
	})
}
