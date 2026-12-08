package comp

import (
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/theme"
)

type InputProps struct {
	Value       *string
	Placeholder string
	Disabled    bool
	// Invalid marks the field as failing validation.
	Invalid bool
	// A11yName names fields whose label is drawn outside.
	A11yName string
}

func Input(c *ui.Context, p InputProps) ui.Element {
	t := theme.T(c)
	e := ui.TextInputBase(c, p.Value)
	if p.Disabled {
		e = e.Disabled(true)
	}
	st := StateOf(e)
	e = e.Height(heightForSize(t, t.Size.ControlMD, t.Text.Body)).
		Padding(0, t.Space.Px12).Radius(t.Radius.Control).
		FontSize(t.Text.Body.Size).FontWeight(t.Text.Body.Weight).
		TextColor(t.Color.Fg.Default).
		Placeholder(p.Placeholder).
		PlaceholderColor(t.Color.Fg.Disabled)
	border := t.Color.Border.Default
	switch {
	case p.Invalid:
		border = t.Color.Danger.Solid
	case p.Disabled:
		border = t.Color.Border.Subtle
	case st.Focused:
		border = t.Color.Border.Focus
	case st.Hovered:
		border = t.Color.Border.Strong
	}
	bg := t.Color.Bg.Input
	if p.Disabled {
		bg = t.Color.Bg.Sunken
	}
	e = e.Background(bg).Border(t.Border.Default, border)
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	}
	return e
}

type TextAreaProps struct {
	Value       *string
	Placeholder string
	Disabled    bool
	MinHeight   float32
	A11yName    string
	// Invalid marks the field as failing validation.
	Invalid bool
	// Bare removes the field frame so a surrounding card owns the border, as
	// the composer does.
	Bare bool
}

func TextArea(c *ui.Context, p TextAreaProps) ui.Element {
	t := theme.T(c)
	min := p.MinHeight
	if min <= 0 {
		min = t.Space.Px64 + t.Space.Px24
	}
	e := ui.TextAreaBase(c, p.Value)
	if p.Disabled {
		e = e.Disabled(true)
	}
	if p.Bare {
		e = e.MinHeight(min).Padding(t.Space.Px16, t.Space.Px12, 0, t.Space.Px12).
			FontSize(t.Text.Body.Size).LineHeight(t.Text.Body.LineHeight).
			TextColor(t.Color.Fg.Default).Placeholder(p.Placeholder).
			PlaceholderColor(t.Color.Fg.Subtle).Background(ui.Transparent)
	} else {
		st := StateOf(e)
		border := t.Color.Border.Default
		switch {
		case p.Invalid:
			border = t.Color.Danger.Border
		case st.Focused:
			border = t.Color.Border.Focus
		case st.Hovered:
			border = t.Color.Border.Strong
		}
		width := t.Border.Default
		if st.Focused {
			width = t.Border.Strong
		}
		e = e.MinHeight(min).Padding(t.Space.Px8, t.Space.Px12).Radius(t.Radius.Control).
			FontSize(t.Text.Body.Size).LineHeight(t.Text.Body.LineHeight).
			TextColor(t.Color.Fg.Default).Placeholder(p.Placeholder).
			PlaceholderColor(t.Color.Fg.Disabled).Background(t.Color.Bg.Input).
			Border(width, border)
	}
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	}
	return e
}

type SwitchProps struct {
	On       *bool
	Disabled bool
	A11yName string
}

// Switch is a toggle. mygo draws it with the native theme's accent, which the
// resolver already set from the token set.
func Switch(c *ui.Context, p SwitchProps) ui.Element {
	e := ui.Switch(c, p.On)
	if p.Disabled {
		e = e.Disabled(true)
	}
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	}
	return e
}

type CheckboxProps struct {
	Checked  *bool
	Label    string
	Disabled bool
}

func Checkbox(c *ui.Context, p CheckboxProps) ui.Element {
	t := theme.T(c)
	e := ui.Checkbox(c, p.Checked, p.Label)
	if p.Disabled {
		e = e.Disabled(true)
	}
	return e.FontSize(t.Text.Body.Size).TextColor(t.Color.Fg.Default)
}

type RadioProps[T comparable] struct {
	Selected *T
	Value    T
	Label    string
	Disabled bool
}

func Radio[T comparable](c *ui.Context, p RadioProps[T]) ui.Element {
	t := theme.T(c)
	e := ui.Radio(c, p.Selected, p.Value, p.Label)
	if p.Disabled {
		e = e.Disabled(true)
	}
	return e.FontSize(t.Text.Body.Size).TextColor(t.Color.Fg.Default)
}

type SliderProps struct {
	Value    *float64
	Min, Max float64
	Disabled bool
	A11yName string
}

func Slider(c *ui.Context, p SliderProps) ui.Element {
	e := ui.Slider(c, p.Value, p.Min, p.Max)
	if p.Disabled {
		e = e.Disabled(true)
	}
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	}
	return e
}

type SegmentedProps struct {
	Selected *int
	Labels   []string
	Disabled bool
	A11yName string
}

func Segmented(c *ui.Context, p SegmentedProps) ui.Element {
	t := theme.T(c)
	e := ui.Segmented(c, p.Selected, p.Labels...)
	if p.Disabled {
		e = e.Disabled(true)
	}
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	}
	return e.Height(heightForSize(t, t.Size.ControlSM+4, t.Text.Label)).Radius(t.Radius.Control)
}
