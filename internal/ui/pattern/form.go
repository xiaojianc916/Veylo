// Package pattern composes components into the repeated shapes of the
// interface: settings pages, form fields, panel headers, empty states, code
// and diff views. Patterns carry no domain concepts; a message card belongs to
// the conversation feature, not here.
package pattern

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/locales"

	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/theme"
)

// FormFieldProps configures FormField.
type FormFieldProps struct {
	Label    string
	Help     string
	Error    string
	Required bool
	// Build draws the control.
	Build func()
}

// FormField is a label, a control, and either help or error text.
func FormField(c *ui.Context, p FormFieldProps) ui.Element {
	t := theme.T(c)
	col := ui.Column(c).Gap(t.Space.Px6)
	col.Children(func() {
		if p.Label != "" {
			ui.Row(c).Gap(t.Space.Px4).AlignItems(ui.Center).Children(func() {
				comp.Text(c, comp.TextProps{Text: p.Label, Style: t.Text.Label, Color: t.Color.Fg.Muted})
				if p.Required {
					comp.Text(c, comp.TextProps{Text: "*", Style: t.Text.Label, Color: t.Color.Danger.Fg})
				}
			})
		}
		if p.Build != nil {
			p.Build()
		}
		if p.Error != "" {
			comp.Text(c, comp.TextProps{Text: p.Error, Style: t.Text.Caption, Color: t.Color.Danger.Fg})
		} else if p.Help != "" {
			comp.Text(c, comp.TextProps{Text: p.Help, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
	})
	return col
}

// The settings page geometry. Every settings surface uses these values: one
// centered column, one page title, one card per group of rows. A page that
// builds its own frame drifts from the rest, so features call SettingsPage.
const (
	// SettingsPageWidth is the settings column's width, padding included.
	SettingsPageWidth float32 = 720
	// SettingsPagePaddingTop is the space above the page title.
	SettingsPagePaddingTop float32 = 28
	// SettingsPagePaddingX insets the page title and every card.
	SettingsPagePaddingX float32 = 32
	// SettingsPagePaddingBottom clears the last card from the window edge.
	SettingsPagePaddingBottom float32 = 56
	// SettingsRowPaddingX is a row's horizontal inset, and how far the divider
	// between rows is inset from the card edge.
	SettingsRowPaddingX float32 = 14
	// SettingsRowPaddingY is a row's vertical inset.
	SettingsRowPaddingY float32 = 11
)

// SettingsPageProps configures SettingsPage.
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
// DIP column holding the page title, its description and the sections below.
func SettingsPage(c *ui.Context, p SettingsPageProps) ui.Element {
	t := theme.T(c)
	scroll := ui.Scroll(c).Fill()
	scroll.Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(SettingsPageWidth).Margin(0, ui.Auto).
			Padding(SettingsPagePaddingTop, SettingsPagePaddingX, SettingsPagePaddingBottom, SettingsPagePaddingX).
			Gap(t.Space.Px24).Children(func() {
			header := ui.Row(c).AlignItems(ui.Center).Gap(t.Space.Px12)
			header.Children(func() {
				ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
					comp.Text(c, comp.TextProps{Text: p.Title, Style: t.Text.PageTitle, Color: t.Color.Fg.Default})
					if p.Description != "" {
						comp.Text(c, comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
					}
				})
				if p.Action != nil {
					ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(p.Action)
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
func SettingsCard(c *ui.Context, build func()) ui.Element {
	t := theme.T(c)
	card := ui.Column(c).Background(t.Color.Bg.Surface).Radius(t.Radius.Card).
		Border(t.Border.Default, t.Color.Border.Card).Clip()
	if build != nil {
		card.Children(build)
	}
	return card
}

// SettingsDivider is the inset rule between rows of one card.
func SettingsDivider(c *ui.Context) ui.Element {
	t := theme.T(c)
	// A row with a horizontal inset on both sides, not FillWidth and a
	// margin: filling the card's width first lets the margin's right side
	// fall off the card, so the rule ended flush with the right edge while
	// its left side was inset.
	return ui.Row(c).Height(t.Border.Default).FillWidth().
		Padding(0, SettingsRowPaddingX).Children(func() {
		ui.Box(c).Height(t.Border.Default).FillWidth().Background(t.Color.Border.Divider)
	})
}

// SettingsSectionProps configures SettingsSection.
type SettingsSectionProps struct {
	Title       string
	Description string
	// Action builds a header control, aligned with the row controls.
	Action func()
	// Build fills the card surface.
	Build func()
}

// SettingsSection is a titled group of settings rows: a small muted label, an
// optional header action, and a card holding the rows.
func SettingsSection(c *ui.Context, p SettingsSectionProps) ui.Element {
	t := theme.T(c)
	section := ui.Column(c).Gap(t.Space.Px8)
	section.Children(func() {
		if p.Title != "" || p.Action != nil {
			header := ui.Row(c).AlignItems(ui.Center).Gap(t.Space.Px12).Padding(0, 2)
			header.Children(func() {
				if p.Title != "" {
					comp.Text(c, comp.TextProps{
						Text: p.Title, Style: t.Text.Caption, Color: t.Color.Fg.Muted,
					}).FontSize(11).FontWeight(600).Grow(1)
				}
				if p.Action != nil {
					p.Action()
				}
			})
		}
		if p.Description != "" {
			comp.Text(c, comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
		if p.Build != nil {
			SettingsCard(c, p.Build)
		}
	})
	return section
}

// SettingsRowProps configures SettingsRow.
type SettingsRowProps struct {
	Title       string
	Description string
	// Detail builds extra lines under the description: badges, chips, meta.
	Detail func()
	// Control builds the trailing controls.
	Control func()
	// Danger tints the title.
	Danger bool
	// Divider draws the inset rule above this row. The second and later rows
	// of a section set it.
	Divider bool
}

// SettingsRow is one setting: title and description on the left, controls on
// the right. It is meant to be built inside a SettingsSection surface.
func SettingsRow(c *ui.Context, p SettingsRowProps) ui.Element {
	t := theme.T(c)
	col := ui.Column(c).FillWidth()
	col.Children(func() {
		if p.Divider {
			SettingsDivider(c)
		}
		row := ui.Row(c).AlignItems(ui.Center).Gap(t.Space.Px16).
			Padding(SettingsRowPaddingY, SettingsRowPaddingX)
		row.Children(func() {
			ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
				color := t.Color.Fg.Default
				if p.Danger {
					color = t.Color.Danger.Fg
				}
				comp.Text(c, comp.TextProps{Text: p.Title, Style: t.Text.Body, Color: color}).
					FontSize(13).FontWeight(500)
				if p.Description != "" {
					comp.Text(c, comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				}
				if p.Detail != nil {
					p.Detail()
				}
			})
			if p.Control != nil {
				ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(p.Control)
			}
		})
	})
	return col
}

// SearchBarProps configures SearchBar.
type SearchBarProps struct {
	Value       *string
	Placeholder string
	// OnClear, when non-nil, shows a clear button while Value is not empty.
	OnClear func()
}

// SearchBar is an input with a leading search icon.
func SearchBar(c *ui.Context, p SearchBarProps) ui.Element {
	t := theme.T(c)
	row := ui.Row(c).AlignItems(ui.Center).Gap(t.Space.Px6).
		Padding(0, t.Space.Px8).Height(t.Size.ControlMD).
		Radius(t.Radius.Control).Background(t.Color.Bg.Surface).
		Border(t.Border.Default, t.Color.Border.Default)
	row.Children(func() {
		comp.Icon(c, comp.IconProps{Name: icon.Search, Size: t.Size.IconSM})
		field := *p.Value
		_ = field
		input := comp.Input(c, comp.InputProps{Value: p.Value, Placeholder: p.Placeholder, A11yName: p.Placeholder})
		_ = input
		if p.OnClear != nil && p.Value != nil && *p.Value != "" {
			btn := comp.IconButton(c, comp.IconButtonProps{Icon: icon.Close, Size: comp.SizeSM, A11yName: locales.DsClear(), Variant: comp.Ghost})
			if btn.Clicked() {
				p.OnClear()
			}
		}
	})
	return row
}

// PanelHeaderProps configures PanelHeader.
type PanelHeaderProps struct {
	Title    string
	Subtitle string
	// Actions builds trailing buttons. Use Toolbar to overflow them.
	Actions func()
}

// PanelHeader is the title bar of a dock panel or page section.
func PanelHeader(c *ui.Context, p PanelHeaderProps) ui.Element {
	t := theme.T(c)
	row := ui.Row(c).AlignItems(ui.Center).Gap(t.Space.Px8).
		Height(40).Padding(0, t.Space.Px12)
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(t.Space.Px0).Children(func() {
			comp.Text(c, comp.TextProps{Text: p.Title, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default})
			if p.Subtitle != "" {
				comp.Text(c, comp.TextProps{Text: p.Subtitle, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			}
		})
		if p.Actions != nil {
			p.Actions()
		}
	})
	return row
}

// ToolbarProps configures Toolbar.
type ToolbarProps struct {
	// Build draws the buttons. The pattern does not measure overflow itself;
	// callers give the least important actions last, and PutOverflow renders
	// them in a menu when space is short.
	Build func()
}

// Toolbar is a horizontal action row.
func Toolbar(c *ui.Context, p ToolbarProps) ui.Element {
	t := theme.T(c)
	row := ui.Row(c).AlignItems(ui.Center).Gap(t.Space.Px2)
	row.Children(func() {
		if p.Build != nil {
			p.Build()
		}
	})
	return row
}

// SettingsBlock is a card of custom content: a preview, an account block or a
// list of cards. It uses the same surface, padding and gap as a settings row,
// so custom content lines up with the plain rows beside it.
func SettingsBlock(c *ui.Context, build func()) ui.Element {
	t := theme.T(c)
	return SettingsCard(c, func() {
		ui.Column(c).Padding(SettingsRowPaddingY, SettingsRowPaddingX).
			Gap(t.Space.Px8).Children(build)
	})
}
