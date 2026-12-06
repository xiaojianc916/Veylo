// Package settingsui generates settings pages from the setting registry.
//
// A module declares a key, its type, default and page once; the page, the
// control and the persistence come from here. A page is still a slot
// (settings.page), so a module can contribute a hand-written page when a
// schema-driven one would be misleading.
package settingsui

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"

	"veylo/internal/base/setting"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// State is the settings page state the app owns. Drafts keep half-typed values
// between frames; errors explain rejected input.
type State struct {
	Drafts map[string]*string
	Errors map[string]string
}

// NewState returns an empty state.
func NewState() *State {
	return &State{Drafts: map[string]*string{}, Errors: map[string]string{}}
}

// draft returns the editable text for key, creating it from initial.
func (s *State) draft(key, initial string) *string {
	if p, ok := s.Drafts[key]; ok {
		return p
	}
	text := initial
	s.Drafts[key] = &text
	return &text
}

// Builder generates pages.
type Builder struct {
	Registry *setting.Registry
	Store    *setting.Store
	State    *State
	// Workspace returns the workspace values apply to. Nil means user scope
	// only.
	Workspace func() setting.Workspace
	// OnChanged is called after a value is stored, so the module can apply it
	// immediately.
	OnChanged func(key string)
}

// Page renders the settings page for pageID.
func (b *Builder) Page(c *ui.Context, pageID string, title, description string) ui.Element {
	t := theme.T(c)
	if b.State == nil {
		b.State = NewState()
	}
	scroll := ui.Scroll(c).Fill()
	scroll.Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(720).Margin(0, ui.Auto).
			Padding(28, 32, 56, 32).
			Gap(t.Space.Px24).Children(func() {
			ui.Column(c).Gap(t.Space.Px2).Children(func() {
				comp.Text(c, comp.TextProps{Text: title, Style: t.Text.PageTitle, Color: t.Color.Fg.Default})
				if description != "" {
					comp.Text(c, comp.TextProps{Text: description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				}
			})
			b.rows(c, pageID)
		})
	})
	return scroll
}

// Body renders only the generated rows of a page, for pages that draw their
// own header or preview above them.
func (b *Builder) Body(c *ui.Context, pageID string) ui.Element {
	t := theme.T(c)
	if b.State == nil {
		b.State = NewState()
	}
	col := ui.Column(c).Gap(t.Space.Px24)
	col.Children(func() { b.rows(c, pageID) })
	return col
}

// rows renders the definitions of pageID, grouped by their Group. Each group
// is one titled card; rows after the first carry the inset divider.
func (b *Builder) rows(c *ui.Context, pageID string) {
	defs := b.Registry.DefinitionsForPage(pageID)
	var order []string
	byGroup := map[string][]setting.Definition{}
	for _, def := range defs {
		if _, ok := byGroup[def.Group]; !ok {
			order = append(order, def.Group)
		}
		byGroup[def.Group] = append(byGroup[def.Group], def)
	}
	for _, group := range order {
		rows := byGroup[group]
		pattern.SettingsSection(c, pattern.SettingsSectionProps{
			Title: sectionTitle(group),
			Build: func() {
				for i, def := range rows {
					b.row(c, def, i > 0)
				}
			},
		})
	}
}

func sectionTitle(group string) string {
	if group == "" {
		return locales.WbGeneral()
	}
	return group
}

// row renders one definition with the control its kind calls for.
func (b *Builder) row(c *ui.Context, def setting.Definition, divider bool) {
	t := theme.T(c)
	ws := setting.Workspace{}
	if b.Workspace != nil {
		ws = b.Workspace()
	}
	value, err := b.Store.Effective(context.Background(), ws, def.Key)
	if err != nil {
		value = def.Default
	}
	pattern.SettingsRow(c, pattern.SettingsRowProps{
		Title:       def.Title,
		Description: description(def),
		Divider:     divider,
		Control: func() {
			if msg := b.State.Errors[def.Key]; msg != "" {
				comp.Text(c, comp.TextProps{Text: msg, Style: t.Text.Caption, Color: t.Color.Danger.Fg})
				return
			}
			b.control(c, def, value)
		},
	})
}

func description(def setting.Definition) string {
	if def.Description != "" {
		return def.Description
	}
	return ""
}

// control draws the editor for def's kind and stores changes.
func (b *Builder) control(c *ui.Context, def setting.Definition, value any) {
	switch def.Kind {
	case setting.KindBool:
		on, _ := value.(bool)
		e := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: def.Title})
		if e.Changed() {
			b.commit(def, on)
		}
	case setting.KindString:
		if len(def.Options) > 0 {
			current, _ := value.(string)
			options := make([]comp.Option[string], 0, len(def.Options))
			for _, o := range def.Options {
				options = append(options, comp.Option[string]{Value: o, Label: optionLabel(def, o)})
			}
			comp.Select(c, comp.SelectProps[string]{
				Selected: &current,
				Options:  options,
				A11yName: def.Title,
			})
			// A select writes through the pointer; the value changes on click.
			if current != value {
				b.commit(def, current)
			}
			return
		}
		draft := b.State.draft(def.Key, stringValue(value))
		e := comp.Input(c, comp.InputProps{Value: draft, A11yName: def.Title})
		if e.Changed() {
			b.commit(def, *draft)
		}
	case setting.KindInt, setting.KindFloat:
		draft := b.State.draft(def.Key, stringValue(value))
		e := comp.Input(c, comp.InputProps{Value: draft, A11yName: def.Title})
		if e.Changed() {
			text := strings.TrimSpace(*draft)
			if def.Kind == setting.KindInt {
				n, err := strconv.Atoi(text)
				if err != nil {
					b.fail(def, locales.WbEnterWholeNumber())
					return
				}
				b.commit(def, n)
				return
			}
			f, err := strconv.ParseFloat(text, 64)
			if err != nil {
				b.fail(def, locales.WbEnterNumber())
				return
			}
			b.commit(def, f)
		}
	case setting.KindStringList:
		list, _ := value.([]string)
		draft := b.State.draft(def.Key, strings.Join(list, "\n"))
		e := comp.TextArea(c, comp.TextAreaProps{Value: draft, MinHeight: 88, A11yName: def.Title})
		if e.Changed() {
			var items []string
			for _, line := range strings.Split(*draft, "\n") {
				if item := strings.TrimSpace(line); item != "" {
					items = append(items, item)
				}
			}
			b.commit(def, items)
		}
	case setting.KindJSON:
		text := b.State.draft(def.Key, "")
		e := comp.TextArea(c, comp.TextAreaProps{Value: text, MinHeight: 120, A11yName: def.Title})
		if e.Changed() {
			var v any
			if err := json.Unmarshal([]byte(*text), &v); err != nil {
				b.fail(def, locales.WbNotValidJSON())
				return
			}
			b.commit(def, v)
		}
	}
}

// stringValue renders an effective value as editable text.
func stringValue(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func (b *Builder) commit(def setting.Definition, value any) {
	if err := b.Store.SetUser(context.Background(), def.Key, value); err != nil {
		b.fail(def, err.Error())
		return
	}
	delete(b.State.Errors, def.Key)
	if b.OnChanged != nil {
		b.OnChanged(def.Key)
	}
}

func (b *Builder) fail(def setting.Definition, msg string) {
	b.State.Errors[def.Key] = msg
}

func optionLabel(def setting.Definition, v string) string {
	if label := def.OptionLabels[v]; label != "" {
		return label
	}
	if v == "" {
		return locales.WbNone()
	}
	return v
}
