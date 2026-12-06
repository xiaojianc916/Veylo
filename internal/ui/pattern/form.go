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

// SettingsSectionProps configures SettingsSection.
type SettingsSectionProps struct {
	Title       string
	Description string
	// Build fills the section.
	Build func()
}

// SettingsSection is a titled group of settings rows.
func SettingsSection(c *ui.Context, p SettingsSectionProps) ui.Element {
	t := theme.T(c)
	section := ui.Column(c).Gap(t.Space.Px12).PaddingBottom(t.Space.Px24)
	section.Children(func() {
		ui.Column(c).Gap(t.Space.Px2).Children(func() {
			comp.Text(c, comp.TextProps{Text: p.Title, Style: t.Text.Title, Color: t.Color.Fg.Default})
			if p.Description != "" {
				comp.Text(c, comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			}
		})
		if p.Build != nil {
			p.Build()
		}
	})
	return section
}

// SettingsRowProps configures SettingsRow.
type SettingsRowProps struct {
	Title       string
	Description string
	// Control builds the trailing control.
	Control func()
	// Danger tints the title.
	Danger bool
}

// SettingsRow is one setting: title and description on the left, control on
// the right.
func SettingsRow(c *ui.Context, p SettingsRowProps) ui.Element {
	t := theme.T(c)
	row := ui.Row(c).AlignItems(ui.Center).Gap(t.Space.Px16).
		Padding(t.Space.Px8, 0).MinHeight(t.Size.ControlLG)
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
			color := t.Color.Fg.Default
			if p.Danger {
				color = t.Color.Danger.Fg
			}
			comp.Text(c, comp.TextProps{Text: p.Title, Style: t.Text.Body, Color: color})
			if p.Description != "" {
				comp.Text(c, comp.TextProps{Text: p.Description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			}
		})
		if p.Control != nil {
			p.Control()
		}
	})
	return row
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
