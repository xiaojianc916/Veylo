package view

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/comp"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/sdk/uischema"
)

type Actions interface {
	Click(node uischema.Node)
}

type noActions struct{}

func (noActions) Click(uischema.Node) {}

func ReadOnly() Actions { return noActions{} }

func Render(root uischema.Node, form *Form, act Actions) ui.Element {
	if form == nil {
		form = newForm()
	}
	if act == nil {
		act = noActions{}
	}
	return renderNode(root, form, act)
}

func renderNode(n uischema.Node, form *Form, act Actions) ui.Element {
	t := theme.T()
	switch n.Type {
	case uischema.Text:
		return comp.Text(comp.TextProps{Text: n.Text, Selectable: true})
	case uischema.Markdown:
		return pattern.MarkdownView(pattern.MarkdownProps{Source: n.Text})
	case uischema.Stack:
		col := ui.Column().Style(s.Gap(t.Space.Px8), s.Align(s.Stretch))
		col.Children(func() {
			for _, child := range n.Children {
				renderNode(child, form, act)
			}
		})
		return col
	case uischema.Row:
		row := ui.Row().Style(s.Gap(t.Space.Px8), s.Align(s.Center))
		row.Children(func() {
			for _, child := range n.Children {
				renderNode(child, form, act)
			}
		})
		return row
	case uischema.Card:
		return comp.Card(comp.CardProps{
			Padding: t.Space.Px12,
			Build: func() {
				for _, child := range n.Children {
					renderNode(child, form, act)
				}
			},
		})
	case uischema.Divider:
		return comp.Divider(comp.DividerProps{})
	case uischema.Spacer:
		return ui.Spacer()
	case uischema.Button:
		btn := comp.Button(comp.ButtonProps{
			Label: n.Text, Size: comp.SizeSM,
			Variant: buttonVariant(n.Level), Disabled: n.Action == nil,
		})
		if n.Action != nil {
			node := n
			btn.OnClick(func() { act.Click(node) })
		}
		return btn
	case uischema.Input:
		return labeled(n, func() {
			sig := form.Text(n)
			e := comp.Input(comp.InputProps{
				Value: sig, Placeholder: n.Placeholder, A11yName: labelOf(n),
			})
			e.OnChange(func() {
				form.syncText(n.ID)
				if n.OnChange {
					notifyChange(act, n)
				}
			})
		})
	case uischema.Textarea:
		return labeled(n, func() {
			sig := form.Text(n)
			e := comp.TextArea(comp.TextAreaProps{
				Value: sig, Placeholder: n.Placeholder, A11yName: labelOf(n),
			})
			e.OnChange(func() {
				form.syncText(n.ID)
				if n.OnChange {
					notifyChange(act, n)
				}
			})
		})
	case uischema.Select:
		options := make([]comp.Option[string], 0, len(n.Options))
		for _, o := range n.Options {
			options = append(options, comp.Option[string]{Value: o.Value, Label: o.Label})
		}
		selected := form.Text(n)
		return labeled(n, func() {
			e := comp.Select(comp.SelectProps[string]{
				Selected: selected, Options: options, Placeholder: n.Placeholder,
				A11yName: labelOf(n),
			})
			e.OnChange(func() {
				form.syncText(n.ID)
				if n.OnChange {
					notifyChange(act, n)
				}
			})
		})
	case uischema.Checkbox:
		sig := form.Checked(n)
		e := comp.Checkbox(comp.CheckboxProps{Checked: sig, Label: n.Label})
		e.OnChange(func() {
			form.syncCheck(n.ID)
			if n.OnChange {
				notifyChange(act, n)
			}
		})
		return e
	case uischema.Table:
		return renderTable(n)
	case uischema.List:
		list := ui.Column().Style(s.Gap(t.Space.Px2), s.Align(s.Stretch))
		list.Children(func() {
			for _, row := range n.Children {
				title := row.Text
				if title == "" {
					title = row.Label
				}
				clickable := row.Action != nil
				item := row
				comp.ListRow(comp.ListRowProps{
					Title: title, Subtitle: row.Hint, Disabled: !clickable,
					OnClick: func() { act.Click(item) },
				})
			}
		})
		return list
	case uischema.Badge:
		return comp.Badge(comp.BadgeProps{Label: n.Text, Tone: badgeTone(n.Level)})
	case uischema.Progress:
		return ui.ProgressBar(n.Fraction)
	case uischema.Image:
		// Declarative images are links, not downloads: the UI thread never
		// starts network work for a plugin.
		return comp.Text(comp.TextProps{Text: n.Source, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	}
	return comp.Text(comp.TextProps{Text: fmt.Sprintf("[%s]", n.Type), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
}

func labeled(n uischema.Node, build func()) ui.Element {
	if n.Label == "" && n.Hint == "" {
		col := ui.Column().Style(s.Gap(tSpace()), s.Align(s.Stretch))
		col.Children(build)
		return col
	}
	t := theme.T()
	col := ui.Column().Style(s.Gap(t.Space.Px4), s.Align(s.Stretch))
	col.Children(func() {
		if n.Label != "" {
			comp.Text(comp.TextProps{Text: n.Label, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		}
		build()
		if n.Hint != "" {
			comp.Text(comp.TextProps{Text: n.Hint, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
	})
	return col
}

func tSpace() float32 { return theme.T().Space.Px4 }

func labelOf(n uischema.Node) string {
	if n.Label != "" {
		return n.Label
	}
	return n.Placeholder
}

func renderTable(n uischema.Node) ui.Element {
	t := theme.T()
	col := ui.Column().Style(s.Gap(t.Space.Px2), s.Align(s.Stretch))
	col.Children(func() {
		for i, row := range n.Rows {
			r := ui.Row().Style(s.Gap(t.Space.Px12), s.Align(s.Center))
			r.Children(func() {
				for _, cell := range row {
					style := t.Text.Body
					color := t.Color.Fg.Default
					if i == 0 {
						style = t.Text.Caption
						color = t.Color.Fg.Muted
					}
					comp.Text(comp.TextProps{Text: cell, Style: style, Color: color, MaxLines: 1})
				}
			})
		}
	})
	return col
}

func buttonVariant(level string) comp.Variant {
	switch level {
	case "primary":
		return comp.Primary
	case "danger":
		return comp.Danger
	case "ghost":
		return comp.Ghost
	}
	return comp.Secondary
}

func badgeTone(level string) comp.Role {
	switch level {
	case "success":
		return comp.RoleSuccess
	case "warning":
		return comp.RoleWarning
	case "danger":
		return comp.RoleDanger
	case "info":
		return comp.RoleInfo
	case "accent":
		return comp.RoleAccent
	}
	return comp.RoleNeutral
}

type ChangeActions interface {
	Change(node uischema.Node)
}

func notifyChange(act Actions, n uischema.Node) {
	if ch, ok := act.(ChangeActions); ok {
		ch.Change(n)
	}
}
