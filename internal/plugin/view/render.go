package view

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/comp"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/sdk/uischema"
)

// Actions receives a rendered tree's interactions. Only activation calls the
// plugin: typing is recorded in the form and read at the next action.
type Actions interface {
	// Click is called when a button, a list row or a link with an action is
	// activated.
	Click(node uischema.Node)
}

// noActions disables every control, for a read-only snapshot.
type noActions struct{}

func (noActions) Click(uischema.Node) {}

// ReadOnly returns Actions that ignore every click, for a snapshot or a tool
// card whose controls are not wired to a plugin.
func ReadOnly() Actions { return noActions{} }

// Render draws a declarative tree with the design system. An unknown node type
// (which validation already replaced) draws as a warning label; a nil form uses
// each node's defaults.
func Render(c *ui.Context, root uischema.Node, form *Form, act Actions) ui.Element {
	if form == nil {
		form = newForm()
	}
	if act == nil {
		act = noActions{}
	}
	return renderNode(c, root, form, act)
}

func renderNode(c *ui.Context, n uischema.Node, form *Form, act Actions) ui.Element {
	t := theme.T(c)
	switch n.Type {
	case uischema.Text:
		return comp.Text(c, comp.TextProps{Text: n.Text, Selectable: true})
	case uischema.Markdown:
		return pattern.MarkdownView(c, pattern.MarkdownProps{Source: n.Text})
	case uischema.Stack:
		col := ui.Column(c).Gap(t.Space.Px8).AlignItems(ui.Stretch)
		col.Children(func() {
			for _, child := range n.Children {
				renderNode(c, child, form, act)
			}
		})
		return col
	case uischema.Row:
		row := ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center)
		row.Children(func() {
			for _, child := range n.Children {
				renderNode(c, child, form, act)
			}
		})
		return row
	case uischema.Card:
		return comp.Card(c, comp.CardProps{
			Padding: t.Space.Px12,
			Build: func() {
				for _, child := range n.Children {
					renderNode(c, child, form, act)
				}
			},
		})
	case uischema.Divider:
		return comp.Divider(c, comp.DividerProps{})
	case uischema.Spacer:
		return ui.Spacer(c)
	case uischema.Button:
		btn := comp.Button(c, comp.ButtonProps{
			Label: n.Text, Size: comp.SizeSM,
			Variant: buttonVariant(n.Level), Disabled: n.Action == nil,
		})
		if btn.Clicked() && n.Action != nil {
			act.Click(n)
		}
		return btn
	case uischema.Input:
		return labeled(c, n, func() {
			e := comp.Input(c, comp.InputProps{
				Value: form.Text(n), Placeholder: n.Placeholder, A11yName: labelOf(n),
			})
			if e.Changed() && n.OnChange {
				notifyChange(act, n)
			}
		})
	case uischema.Textarea:
		return labeled(c, n, func() {
			e := comp.TextArea(c, comp.TextAreaProps{
				Value: form.Text(n), Placeholder: n.Placeholder, A11yName: labelOf(n),
			})
			if e.Changed() && n.OnChange {
				notifyChange(act, n)
			}
		})
	case uischema.Select:
		options := make([]comp.Option[string], 0, len(n.Options))
		for _, o := range n.Options {
			options = append(options, comp.Option[string]{Value: o.Value, Label: o.Label})
		}
		selected := form.Text(n)
		return labeled(c, n, func() {
			e := comp.Select(c, comp.SelectProps[string]{
				Selected: selected, Options: options, Placeholder: n.Placeholder,
				A11yName: labelOf(n),
			})
			if e.Changed() && n.OnChange {
				notifyChange(act, n)
			}
		})
	case uischema.Checkbox:
		e := comp.Checkbox(c, comp.CheckboxProps{Checked: form.Checked(n), Label: n.Label})
		if e.Changed() && n.OnChange {
			notifyChange(act, n)
		}
		return e
	case uischema.Table:
		return renderTable(c, n)
	case uischema.List:
		list := ui.Column(c).Gap(t.Space.Px2).AlignItems(ui.Stretch)
		list.Children(func() {
			for _, row := range n.Children {
				title := row.Text
				if title == "" {
					title = row.Label
				}
				clickable := row.Action != nil
				item := row
				comp.ListRow(c, comp.ListRowProps{
					Title: title, Subtitle: row.Hint, Disabled: !clickable,
					OnClick: func() { act.Click(item) },
				})
			}
		})
		return list
	case uischema.Badge:
		return comp.Badge(c, comp.BadgeProps{Label: n.Text, Tone: badgeTone(n.Level)})
	case uischema.Progress:
		return ui.Progress(c, n.Fraction)
	case uischema.Image:
		// Declarative images are links, not downloads: the UI thread never
		// starts network work for a plugin.
		return comp.Text(c, comp.TextProps{Text: n.Source, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	}
	return comp.Text(c, comp.TextProps{Text: fmt.Sprintf("[%s]", n.Type), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
}

// labeled wraps a control in its caption and hint. build constructs the control
// inside the column because mygo attaches children as they are built.
func labeled(c *ui.Context, n uischema.Node, build func()) ui.Element {
	if n.Label == "" && n.Hint == "" {
		col := ui.Column(c).Gap(tSpace(c)).AlignItems(ui.Stretch)
		col.Children(build)
		return col
	}
	t := theme.T(c)
	col := ui.Column(c).Gap(t.Space.Px4).AlignItems(ui.Stretch)
	col.Children(func() {
		if n.Label != "" {
			comp.Text(c, comp.TextProps{Text: n.Label, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		}
		build()
		if n.Hint != "" {
			comp.Text(c, comp.TextProps{Text: n.Hint, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
	})
	return col
}

func tSpace(c *ui.Context) float32 { return theme.T(c).Space.Px4 }

func labelOf(n uischema.Node) string {
	if n.Label != "" {
		return n.Label
	}
	return n.Placeholder
}

// renderTable draws a table as rows of cells; the first row is the header.
func renderTable(c *ui.Context, n uischema.Node) ui.Element {
	t := theme.T(c)
	col := ui.Column(c).Gap(t.Space.Px2).AlignItems(ui.Stretch)
	col.Children(func() {
		for i, row := range n.Rows {
			r := ui.Row(c).Gap(t.Space.Px12).AlignItems(ui.Center)
			r.Children(func() {
				for _, cell := range row {
					style := t.Text.Body
					color := t.Color.Fg.Default
					if i == 0 {
						style = t.Text.Caption
						color = t.Color.Fg.Muted
					}
					comp.Text(c, comp.TextProps{Text: cell, Style: style, Color: color, MaxLines: 1})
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

// ChangeActions is implemented by a host that wants onChange notifications.
// The form value has already been updated when it is called.
type ChangeActions interface {
	Change(node uischema.Node)
}

func notifyChange(act Actions, n uischema.Node) {
	if ch, ok := act.(ChangeActions); ok {
		ch.Change(n)
	}
}
