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

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"

	"veylo/internal/base/setting"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// State is the settings page state the app owns and makes with NewState.
//
// The values a control edits are signals: the view runs once, so a half-typed
// draft or a rejected value updates only what follows it.
type State struct {
	// Drafts keeps the text of text, number, list and JSON fields between
	// edits, keyed by setting.
	Drafts map[string]*ui.Signal[string]
	// Bools keeps the switch of a boolean setting, keyed by setting.
	Bools map[string]*ui.Signal[bool]
	// Errors keeps the last rejection of a setting's input; "" shows the
	// control.
	Errors map[string]*ui.Signal[string]
}

// NewState returns the settings page state with its signals made.
func NewState() *State {
	s := &State{}
	s.ensure()
	return s
}

// ensure makes the maps of a state built as a literal, so a zero State still
// draws.
func (s *State) ensure() {
	if s.Drafts == nil {
		s.Drafts = map[string]*ui.Signal[string]{}
	}
	if s.Bools == nil {
		s.Bools = map[string]*ui.Signal[bool]{}
	}
	if s.Errors == nil {
		s.Errors = map[string]*ui.Signal[string]{}
	}
}

// draft returns the editable text for key, creating it from initial.
func (s *State) draft(key, initial string) *ui.Signal[string] {
	s.ensure()
	if sig, ok := s.Drafts[key]; ok {
		return sig
	}
	sig := ui.NewSignal(initial)
	s.Drafts[key] = sig
	return sig
}

// boolean returns the switch for key, creating it from initial.
func (s *State) boolean(key string, initial bool) *ui.Signal[bool] {
	s.ensure()
	if sig, ok := s.Bools[key]; ok {
		return sig
	}
	sig := ui.NewSignal(initial)
	s.Bools[key] = sig
	return sig
}

// errorOf returns the rejection message for key, "" when the input is valid.
func (s *State) errorOf(key string) *ui.Signal[string] {
	s.ensure()
	if sig, ok := s.Errors[key]; ok {
		return sig
	}
	sig := ui.NewSignal("")
	s.Errors[key] = sig
	return sig
}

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

// state returns the builder's state, making a fresh one when the app gave none.
func (b *Builder) state() *State {
	if b.State == nil {
		b.State = NewState()
	}
	b.State.ensure()
	return b.State
}

// themed runs fn under the theme the page was built with. mygo makes the
// branches of Show after the page's first run, when the caller's token scope
// is no longer on the stack.
func themed(res *theme.Resolved, fn func()) {
	if res != nil {
		theme.PushScope(res)
		defer theme.PopScope()
	}
	fn()
}

func (b *Builder) Page(pageID string, title, description string) ui.Element {
	t := theme.T()
	b.state()
	scroll := ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill))
	scroll.Children(func() {
		ui.Column().Style(
			style.Width(style.Percent(100)), style.MaxWidth(720), style.Margin(0, style.AutoMargin),
			style.Padding(28, 32, 56, 32), style.Gap(t.Space.Px24),
		).Children(func() {
			ui.Column().Style(style.Gap(t.Space.Px2)).Children(func() {
				comp.Text(comp.TextProps{Text: title, Style: t.Text.PageTitle, Color: t.Color.Fg.Default})
				if description != "" {
					comp.Text(comp.TextProps{Text: description, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				}
			})
			b.rows(pageID)
		})
	})
	return scroll
}

// Body renders only the generated rows of a page, for pages that draw their
// own header or preview above them.
func (b *Builder) Body(pageID string) ui.Element {
	t := theme.T()
	b.state()
	col := ui.Column().Style(style.Gap(t.Space.Px24))
	col.Children(func() { b.rows(pageID) })
	return col
}

// rows renders the definitions of pageID, grouped by their Group. Each group
// is one titled card; rows after the first carry the inset divider.
func (b *Builder) rows(pageID string) {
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
		pattern.SettingsSection(pattern.SettingsSectionProps{
			Title: sectionTitle(group),
			Build: func() {
				for i, def := range rows {
					b.row(def, i > 0)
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

func (b *Builder) row(def setting.Definition, divider bool) {
	t := theme.T()
	res := theme.Current()
	ws := setting.Workspace{}
	if b.Workspace != nil {
		ws = b.Workspace()
	}
	value, err := b.Store.Effective(context.Background(), ws, def.Key)
	if err != nil {
		value = def.Default
	}
	pattern.SettingsRow(pattern.SettingsRowProps{
		Title:       def.Title,
		Description: description(def),
		Divider:     divider,
		Control: func() {
			rejected := b.state().errorOf(def.Key)
			ui.Dynamic(func() {
				themed(res, func() {
					if msg := rejected.Get(); msg != "" {
						comp.Text(comp.TextProps{Text: msg, Style: t.Text.Caption, Color: t.Color.Danger.Fg})
						return
					}
					b.control(def, value)
				})
			})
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
func (b *Builder) control(def setting.Definition, value any) {
	st := b.state()
	switch def.Kind {
	case setting.KindBool:
		on, _ := value.(bool)
		sig := st.boolean(def.Key, on)
		comp.Switch(comp.SwitchProps{On: sig, A11yName: def.Title}).OnChange(func() {
			b.commit(def, sig.Peek())
		})
	case setting.KindString:
		if len(def.Options) > 0 {
			current := st.draft(def.Key, stringValue(value))
			options := make([]comp.Option[string], 0, len(def.Options))
			for _, o := range def.Options {
				options = append(options, comp.Option[string]{Value: o, Label: optionLabel(def, o)})
			}
			comp.Select(comp.SelectProps[string]{
				Selected: current,
				Options:  options,
				A11yName: def.Title,
			}).OnChange(func() {
				b.commit(def, current.Peek())
			})
			return
		}
		draft := st.draft(def.Key, stringValue(value))
		comp.Input(comp.InputProps{Value: draft, A11yName: def.Title}).OnChange(func() {
			b.commit(def, draft.Peek())
		})
	case setting.KindInt, setting.KindFloat:
		draft := st.draft(def.Key, stringValue(value))
		comp.Input(comp.InputProps{Value: draft, A11yName: def.Title}).OnChange(func() {
			text := strings.TrimSpace(draft.Peek())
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
		})
	case setting.KindStringList:
		list, _ := value.([]string)
		draft := st.draft(def.Key, strings.Join(list, "\n"))
		comp.TextArea(comp.TextAreaProps{Value: draft, MinHeight: 88, A11yName: def.Title}).OnChange(func() {
			var items []string
			for _, line := range strings.Split(draft.Peek(), "\n") {
				if item := strings.TrimSpace(line); item != "" {
					items = append(items, item)
				}
			}
			b.commit(def, items)
		})
	case setting.KindJSON:
		initial := "{}"
		if value != nil {
			if raw, err := json.MarshalIndent(value, "", "  "); err == nil {
				initial = string(raw)
			}
		}
		text := st.draft(def.Key, initial)
		comp.TextArea(comp.TextAreaProps{Value: text, MinHeight: 120, A11yName: def.Title}).OnChange(func() {
			var v any
			if err := json.Unmarshal([]byte(text.Peek()), &v); err != nil {
				b.fail(def, locales.WbNotValidJSON())
				return
			}
			b.commit(def, v)
		})
	}
}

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
	b.state().errorOf(def.Key).Set("")
	if b.OnChanged != nil {
		b.OnChanged(def.Key)
	}
}

func (b *Builder) fail(def setting.Definition, msg string) {
	b.state().errorOf(def.Key).Set(msg)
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
