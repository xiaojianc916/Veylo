// Package gallery renders every component in every variant, state, appearance
// and accessibility mode. It is a development route: the release build does
// not link it, and it is the place to check a change against the design system
// rather than against the app.
package gallery

import (
	"github.com/egoist/mygo/style"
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
func (g *Gallery) View() ui.Element {
	c := ui.Current()
	// The resolver is a field fixed as the gallery is mounted, so a plain
	// branch is right: the view runs once.
	if g.Resolver == nil {
		return ui.Column()
	}
	prefs := ui.Untrack(c.Preferences)
	root := ui.Row().Style(style.Gap(24), style.Padding(24), style.Align(style.Start))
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
					g.Resolver.ScopeResolved(in, func() {
						g.sections()
					})
				}
			}
		}
	})
	return root
}

func (g *Gallery) sections() {
	t := theme.T()
	// Demo state: the widgets write these signals, and the gallery view runs
	// once per mount, so they are made here and live as long as the page.
	draft := ui.NewSignal("Text")
	field := ui.NewSignal("Value")
	invalidField := ui.NewSignal("")
	on := ui.NewSignal(true)
	choice := ui.NewSignal("one")
	value := ui.NewSignal(40.0)
	seg := ui.NewSignal(0)
	combo := ui.NewSignal("One")
	search := ui.NewSignal("query")
	foldOpen := ui.NewSignal(true)
	tab := ui.NewSignal(0)
	rowOn := ui.NewSignal(true)
	g.header("Buttons")
	ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
		for _, v := range []comp.Variant{comp.Secondary, comp.Primary, comp.Ghost, comp.Danger} {
			comp.Button(comp.ButtonProps{Label: "Button", Variant: v})
		}
	})
	ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
		for _, v := range []comp.Variant{comp.Secondary, comp.Primary, comp.Ghost, comp.Danger} {
			comp.Button(comp.ButtonProps{Label: "Disabled", Variant: v, Disabled: true})
		}
	})
	ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
		for _, s := range []comp.Size{comp.SizeSM, comp.SizeMD, comp.SizeLG} {
			comp.Button(comp.ButtonProps{Label: "Size", Size: s})
		}
		comp.Button(comp.ButtonProps{Label: "Loading", Loading: true})
		comp.IconButton(comp.IconButtonProps{Icon: icon.Plus, A11yName: "Add"})
		comp.IconButton(comp.IconButtonProps{Icon: icon.Settings, Variant: comp.Ghost, A11yName: "Settings"})
	})

	g.header("Text")
	comp.Text(comp.TextProps{Text: "Heading", Style: t.Text.Heading})
	comp.Text(comp.TextProps{Text: "Title", Style: t.Text.Title})
	comp.Text(comp.TextProps{Text: "Body text in the interface default", Style: t.Text.Body})
	comp.Text(comp.TextProps{Text: "Body strong", Style: t.Text.BodyStrong})
	comp.Text(comp.TextProps{Text: "Prose text, as in a message", Style: t.Text.Prose})
	comp.Text(comp.TextProps{Text: "Caption and metadata", Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	comp.Text(comp.TextProps{Text: "Code inline", Style: t.Text.CodeInline, Color: t.Syntax.Keyword})

	g.header("Basics")
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		comp.Avatar(comp.AvatarProps{Name: "Veylo", Size: 28})
		comp.Spinner(comp.SpinnerProps{})
		comp.Tooltip(comp.TooltipProps{Text: "Tooltip text", Trigger: func() {
			comp.Button(comp.ButtonProps{Label: "Hover me"})
		}})
	})
	comp.Divider(comp.DividerProps{})
	comp.Toast(comp.ToastProps{Text: "Saved", Tone: comp.RoleSuccess})

	g.header("Badges and chips")
	ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
		for _, r := range []comp.Role{comp.RoleNeutral, comp.RoleAccent, comp.RoleSuccess, comp.RoleWarning, comp.RoleDanger, comp.RoleInfo} {
			comp.Badge(comp.BadgeProps{Label: "Status", Tone: r})
		}
	})
	ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
		comp.Chip(comp.ChipProps{Label: "Chip", Icon: icon.Sparkles})
		comp.Chip(comp.ChipProps{Label: "Selected", Selected: true})
		comp.Chip(comp.ChipProps{Label: "Removable", OnRemove: func() {}})
		comp.Kbd(comp.KbdProps{Keys: "Cmd+K"})
	})

	g.header("Inputs")
	comp.Input(comp.InputProps{Value: draft, Placeholder: "Placeholder"})
	comp.Input(comp.InputProps{Value: draft, Invalid: true})
	comp.TextArea(comp.TextAreaProps{Value: draft, Placeholder: "Multi-line"})
	comp.Checkbox(comp.CheckboxProps{Checked: on, Label: "Check box"})
	comp.Radio(comp.RadioProps[string]{Selected: choice, Value: "one", Label: "Radio"})
	comp.Switch(comp.SwitchProps{On: on, A11yName: "Switch"})
	comp.Slider(comp.SliderProps{Value: value, Min: 0, Max: 100, A11yName: "Slider"})
	comp.Segmented(comp.SegmentedProps{Selected: seg, Labels: []string{"One", "Two", "Three"}})
	comp.Select(comp.SelectProps[string]{
		Selected: choice,
		Options:  []comp.Option[string]{{Value: "one", Label: "One"}, {Value: "two", Label: "Two"}},
	})
	comp.Combobox(comp.ComboboxProps{
		Value: combo, Placeholder: "Combobox", A11yName: "Combobox",
		Options: []comp.Option[string]{{Value: "one", Label: "One"}, {Value: "two", Label: "Two"}},
	})
	pattern.SearchBar(pattern.SearchBarProps{Value: search, Placeholder: "Search", OnClear: func() {}})
	pattern.FormField(pattern.FormFieldProps{Label: "Form field", Help: "Help text sits under the control.", Required: true, Build: func() {
		comp.Input(comp.InputProps{Value: field})
	}})
	pattern.FormField(pattern.FormFieldProps{Label: "Invalid field", Error: "This value is required.", Build: func() {
		comp.Input(comp.InputProps{Value: invalidField, Invalid: true})
	}})
	comp.Collapsible(comp.CollapsibleProps{Open: foldOpen, Title: "Collapsible", Summary: "3 items", Build: func() {
		comp.Text(comp.TextProps{Text: "Collapsible body", Style: t.Text.Body})
	}})

	pattern.Toolbar(pattern.ToolbarProps{
		Max: 2,
		Items: []pattern.ToolbarItem{
			{Icon: icon.Copy, Label: "Copy"},
			{Icon: icon.Refresh, Label: "Refresh"},
			{Icon: icon.Trash, Label: "Delete"},
		},
	})

	g.header("Containers")
	comp.Card(comp.CardProps{Build: func() {
		comp.Text(comp.TextProps{Text: "Card content", Style: t.Text.Body})
	}})
	comp.ListRow(comp.ListRowProps{Title: "List row", Subtitle: "Subtitle", Icon: icon.Message})
	comp.ListRow(comp.ListRowProps{Title: "Selected row", Icon: icon.Message, Selected: true})
	comp.Tabs(comp.TabsProps{Selected: tab, Labels: []string{"Tab", "Second"}})

	g.header("Patterns")
	pattern.EmptyState(pattern.EmptyStateProps{Icon: icon.Message, Title: "Nothing here yet", Description: "Empty states explain what to do next."})
	pattern.Banner(pattern.BannerProps{Title: "Notice", Text: "Banners explain the current state.", Tone: comp.RoleWarning})
	pattern.Skeleton(pattern.SkeletonProps{Lines: 3})
	pattern.KeyValue(pattern.KeyValueProps{Rows: []pattern.KeyValueRow{{Key: "Model", Value: "gpt-4"}, {Key: "Tokens", Value: "1,204"}}})
	pattern.CodeBlock(pattern.CodeBlockProps{Code: "func main() {\n\tfmt.Println(\"hello\")\n}", Language: "go", ShowLineNumbers: true})
	pattern.DiffView(pattern.DiffViewProps{Diff: "@@ -1,2 +1,2 @@\n-old\n+new\n same", ShowLineNumbers: true})
	pattern.MarkdownView(pattern.MarkdownProps{Source: "**Markdown** with a [link](https://example.com).", OnLink: func(string) {}})
	pattern.TerminalView(pattern.TerminalProps{Output: "$ go test ./...\n\x1b[32mok\x1b[0m  veylo/internal/app"})
	pattern.PanelHeader(pattern.PanelHeaderProps{Title: "Panel header", Subtitle: "Subtitle", Actions: func() {
		comp.Button(comp.ButtonProps{Label: "Action"})
	}})
	pattern.SettingsSection(pattern.SettingsSectionProps{Title: "Settings section", Description: "A group of rows.", Build: func() {
		pattern.SettingsRow(pattern.SettingsRowProps{Title: "Settings row", Description: "Description on the left.", Control: func() {
			comp.Switch(comp.SwitchProps{On: rowOn, A11yName: "Row switch"})
		}})
	}})

	g.header("Tokens")
	swatches := []struct {
		name  string
		color style.Color
	}{
		{"bg.canvas", t.Color.Bg.Canvas}, {"bg.surface", t.Color.Bg.Surface},
		{"bg.sunken", t.Color.Bg.Sunken}, {"fg.default", t.Color.Fg.Default},
		{"fg.muted", t.Color.Fg.Muted}, {"border.default", t.Color.Border.Default},
		{"accent.solid", t.Color.Accent.Solid}, {"accent.subtle", t.Color.Accent.Subtle},
		{"danger.solid", t.Color.Danger.Solid}, {"warning.solid", t.Color.Warning.Solid},
		{"success.solid", t.Color.Success.Solid}, {"info.solid", t.Color.Info.Solid},
	}
	ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
		for _, s := range swatches {
			ui.Row().Style(style.Width(76), style.Height(44), style.Radius(6), style.Background(s.color), style.BorderWidth(t.Border.Hairline), style.BorderColor(t.Color.Border.Default))
		}
	})
}

func (g *Gallery) header(title string) {
	t := theme.T()
	comp.Text(comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
}
