// Package gallery renders every component in every variant, state, appearance
// and accessibility mode. It is a development route: the release build does
// not link it, and it is the place to check a change against the design system
// rather than against the app.
package gallery

import (
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

type Gallery struct {
	Resolver *theme.Resolver
}

// View builds the whole gallery: two appearance columns, each with a normal
// and a high-contrast pass, at 1x and 1.5x text.
func (g *Gallery) View(c *ui.Context) ui.Element {
	if g.Resolver == nil {
		return ui.Column(c)
	}
	prefs := c.Preferences()
	root := ui.Row(c).Gap(24).Padding(24).AlignItems(ui.Start)
	root.Children(func() {
		for _, app := range []token.Appearance{token.Light, token.Dark} {
			for _, scale := range []float32{1, 1.5} {
				for _, hc := range []theme.HCMode{theme.HCOff, theme.HCOn} {
					p := prefs
					p.TextScale = scale
					in := theme.Inputs{
						Prefs:        p,
						Mode:         theme.ModeLight,
						LightID:      theme.DefaultThemeID,
						DarkID:       theme.DefaultThemeID,
						HighContrast: hc,
						RegistryRev:  g.Resolver.Registry().Revision(),
					}
					if app == token.Dark {
						in.Mode = theme.ModeDark
					}
					g.Resolver.ScopeResolved(c, in, func() {
						column := ui.Column(c).Gap(20).Width(340).Padding(16).
							Radius(12).Border(1, theme.T(c).Color.Border.Default).
							Background(theme.T(c).Color.Bg.Canvas)
						_ = column
						g.sections(c)
					})
				}
			}
		}
	})
	return root
}

func (g *Gallery) sections(c *ui.Context) {
	t := theme.T(c)
	g.header(c, "Buttons")
	ui.Row(c).Gap(8).Wrap().Children(func() {
		for _, v := range []comp.Variant{comp.Secondary, comp.Primary, comp.Ghost, comp.Danger} {
			comp.Button(c, comp.ButtonProps{Label: "Button", Variant: v})
		}
	})
	ui.Row(c).Gap(8).Wrap().Children(func() {
		for _, v := range []comp.Variant{comp.Secondary, comp.Primary, comp.Ghost, comp.Danger} {
			comp.Button(c, comp.ButtonProps{Label: "Disabled", Variant: v, Disabled: true})
		}
	})
	ui.Row(c).Gap(8).Wrap().Children(func() {
		for _, s := range []comp.Size{comp.SizeSM, comp.SizeMD, comp.SizeLG} {
			comp.Button(c, comp.ButtonProps{Label: "Size", Size: s})
		}
		comp.Button(c, comp.ButtonProps{Label: "Loading", Loading: true})
		comp.IconButton(c, comp.IconButtonProps{Icon: icon.Plus, A11yName: "Add"})
		comp.IconButton(c, comp.IconButtonProps{Icon: icon.Settings, Variant: comp.Ghost, A11yName: "Settings"})
	})

	g.header(c, "Text")
	comp.Text(c, comp.TextProps{Text: "Heading", Style: t.Text.Heading})
	comp.Text(c, comp.TextProps{Text: "Title", Style: t.Text.Title})
	comp.Text(c, comp.TextProps{Text: "Body text in the interface default", Style: t.Text.Body})
	comp.Text(c, comp.TextProps{Text: "Body strong", Style: t.Text.BodyStrong})
	comp.Text(c, comp.TextProps{Text: "Prose text, as in a message", Style: t.Text.Prose})
	comp.Text(c, comp.TextProps{Text: "Caption and metadata", Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	comp.Text(c, comp.TextProps{Text: "Code inline", Style: t.Text.CodeInline, Color: t.Syntax.Keyword})

	g.header(c, "Basics")
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		comp.Avatar(c, comp.AvatarProps{Name: "Veylo", Size: 28})
		comp.Spinner(c, comp.SpinnerProps{})
		comp.Tooltip(c, comp.TooltipProps{Text: "Tooltip text", Trigger: func() {
			comp.Button(c, comp.ButtonProps{Label: "Hover me"})
		}})
	})
	comp.Divider(c, comp.DividerProps{})
	comp.Toast(c, comp.ToastProps{Text: "Saved", Tone: comp.RoleSuccess})

	g.header(c, "Badges and chips")
	ui.Row(c).Gap(6).Wrap().Children(func() {
		for _, r := range []comp.Role{comp.RoleNeutral, comp.RoleAccent, comp.RoleSuccess, comp.RoleWarning, comp.RoleDanger, comp.RoleInfo} {
			comp.Badge(c, comp.BadgeProps{Label: "Status", Tone: r})
		}
	})
	ui.Row(c).Gap(6).Wrap().Children(func() {
		comp.Chip(c, comp.ChipProps{Label: "Chip", Icon: icon.Sparkles})
		comp.Chip(c, comp.ChipProps{Label: "Selected", Selected: true})
		comp.Chip(c, comp.ChipProps{Label: "Removable", OnRemove: func() {}})
		comp.Kbd(c, comp.KbdProps{Keys: "Cmd+K"})
	})

	g.header(c, "Inputs")
	draft := "Text"
	comp.Input(c, comp.InputProps{Value: &draft, Placeholder: "Placeholder"})
	comp.Input(c, comp.InputProps{Value: &draft, Invalid: true})
	comp.TextArea(c, comp.TextAreaProps{Value: &draft, Placeholder: "Multi-line"})
	on := true
	comp.Checkbox(c, comp.CheckboxProps{Checked: &on, Label: "Check box"})
	choice := "one"
	comp.Radio(c, comp.RadioProps[string]{Selected: &choice, Value: "one", Label: "Radio"})
	comp.Switch(c, comp.SwitchProps{On: &on, A11yName: "Switch"})
	value := 40.0
	comp.Slider(c, comp.SliderProps{Value: &value, Min: 0, Max: 100, A11yName: "Slider"})
	seg := 0
	comp.Segmented(c, comp.SegmentedProps{Selected: &seg, Labels: []string{"One", "Two", "Three"}})
	comp.Select(c, comp.SelectProps[string]{
		Selected: &choice,
		Options:  []comp.Option[string]{{Value: "one", Label: "One"}, {Value: "two", Label: "Two"}},
	})
	combo := "One"
	comp.Combobox(c, comp.ComboboxProps{
		Value: &combo, Placeholder: "Combobox", A11yName: "Combobox",
		Options: []comp.Option[string]{{Value: "one", Label: "One"}, {Value: "two", Label: "Two"}},
	})
	search := "query"
	pattern.SearchBar(c, pattern.SearchBarProps{Value: &search, Placeholder: "Search", OnClear: func() {}})
	pattern.FormField(c, pattern.FormFieldProps{Label: "Form field", Help: "Help text sits under the control.", Required: true, Build: func() {
		field := "Value"
		comp.Input(c, comp.InputProps{Value: &field})
	}})
	pattern.FormField(c, pattern.FormFieldProps{Label: "Invalid field", Error: "This value is required.", Build: func() {
		field := ""
		comp.Input(c, comp.InputProps{Value: &field, Invalid: true})
	}})
	foldOpen := true
	comp.Collapsible(c, comp.CollapsibleProps{Open: &foldOpen, Title: "Collapsible", Summary: "3 items", Build: func() {
		comp.Text(c, comp.TextProps{Text: "Collapsible body", Style: t.Text.Body})
	}})

	pattern.Toolbar(c, pattern.ToolbarProps{
		Max: 2,
		Items: []pattern.ToolbarItem{
			{Icon: icon.Copy, Label: "Copy"},
			{Icon: icon.Refresh, Label: "Refresh"},
			{Icon: icon.Trash, Label: "Delete"},
		},
	})

	g.header(c, "Containers")
	comp.Card(c, comp.CardProps{Build: func() {
		comp.Text(c, comp.TextProps{Text: "Card content", Style: t.Text.Body})
	}})
	comp.ListRow(c, comp.ListRowProps{Title: "List row", Subtitle: "Subtitle", Icon: icon.Message})
	comp.ListRow(c, comp.ListRowProps{Title: "Selected row", Icon: icon.Message, Selected: true})
	tab := 0
	comp.Tabs(c, comp.TabsProps{Selected: &tab, Labels: []string{"Tab", "Second"}})

	g.header(c, "Patterns")
	pattern.EmptyState(c, pattern.EmptyStateProps{Icon: icon.Message, Title: "Nothing here yet", Description: "Empty states explain what to do next."})
	pattern.Banner(c, pattern.BannerProps{Title: "Notice", Text: "Banners explain the current state.", Tone: comp.RoleWarning})
	pattern.Skeleton(c, pattern.SkeletonProps{Lines: 3})
	pattern.KeyValue(c, pattern.KeyValueProps{Rows: []pattern.KeyValueRow{{Key: "Model", Value: "gpt-4"}, {Key: "Tokens", Value: "1,204"}}})
	pattern.CodeBlock(c, pattern.CodeBlockProps{Code: "func main() {\n\tfmt.Println(\"hello\")\n}", Language: "go", ShowLineNumbers: true})
	pattern.DiffView(c, pattern.DiffViewProps{Diff: "@@ -1,2 +1,2 @@\n-old\n+new\n same", ShowLineNumbers: true})
	pattern.MarkdownView(c, pattern.MarkdownProps{Source: "**Markdown** with a [link](https://example.com).", OnLink: func(string) {}})
	pattern.TerminalView(c, pattern.TerminalProps{Output: "$ go test ./...\n\x1b[32mok\x1b[0m  veylo/internal/app"})
	pattern.PanelHeader(c, pattern.PanelHeaderProps{Title: "Panel header", Subtitle: "Subtitle", Actions: func() {
		comp.Button(c, comp.ButtonProps{Label: "Action"})
	}})
	pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: "Settings section", Description: "A group of rows.", Build: func() {
		rowOn := true
		pattern.SettingsRow(c, pattern.SettingsRowProps{Title: "Settings row", Description: "Description on the left.", Control: func() {
			comp.Switch(c, comp.SwitchProps{On: &rowOn, A11yName: "Row switch"})
		}})
	}})

	g.header(c, "Tokens")
	swatches := []struct {
		name  string
		color ui.Color
	}{
		{"bg.canvas", t.Color.Bg.Canvas}, {"bg.surface", t.Color.Bg.Surface},
		{"bg.sunken", t.Color.Bg.Sunken}, {"fg.default", t.Color.Fg.Default},
		{"fg.muted", t.Color.Fg.Muted}, {"border.default", t.Color.Border.Default},
		{"accent.solid", t.Color.Accent.Solid}, {"accent.subtle", t.Color.Accent.Subtle},
		{"danger.solid", t.Color.Danger.Solid}, {"warning.solid", t.Color.Warning.Solid},
		{"success.solid", t.Color.Success.Solid}, {"info.solid", t.Color.Info.Solid},
	}
	ui.Row(c).Gap(6).Wrap().Children(func() {
		for _, s := range swatches {
			ui.Row(c).Width(76).Height(44).Radius(6).Background(s.color).
				Border(1, t.Color.Border.Default)
		}
	})
}

func (g *Gallery) header(c *ui.Context, title string) {
	t := theme.T(c)
	comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
}
