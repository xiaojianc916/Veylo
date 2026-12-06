package comp

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/ui/theme"
)

// InputProps configures Input.
type InputProps struct {
	Value       *string
	Placeholder string
	Disabled    bool
	// Invalid marks the field as failing validation.
	Invalid bool
	// A11yName names fields whose label is drawn outside.
	A11yName string
}

// Input is a single-line text field.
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

// TextAreaProps configures TextArea.
type TextAreaProps struct {
	Value       *string
	Placeholder string
	Disabled    bool
	MinHeight   float32
	A11yName    string
	// Bare removes the field frame so a surrounding card owns the border, as
	// the composer does.
	Bare bool
}

// TextArea is a multi-line text field.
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
		e = e.MinHeight(min).Padding(t.Space.Px8, t.Space.Px12).Radius(t.Radius.Control).
			FontSize(t.Text.Body.Size).LineHeight(t.Text.Body.LineHeight).
			TextColor(t.Color.Fg.Default).Placeholder(p.Placeholder).
			PlaceholderColor(t.Color.Fg.Disabled).Background(t.Color.Bg.Input).
			Border(t.Border.Default, t.Color.Border.Default)
	}
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	}
	return e
}

// SwitchProps configures Switch.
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

// CheckboxProps configures Checkbox.
type CheckboxProps struct {
	Checked  *bool
	Label    string
	Disabled bool
}

// Checkbox is a labeled check box.
func Checkbox(c *ui.Context, p CheckboxProps) ui.Element {
	t := theme.T(c)
	e := ui.Checkbox(c, p.Checked, p.Label)
	if p.Disabled {
		e = e.Disabled(true)
	}
	return e.FontSize(t.Text.Body.Size).TextColor(t.Color.Fg.Default)
}

// RadioProps configures Radio.
type RadioProps[T comparable] struct {
	Selected *T
	Value    T
	Label    string
	Disabled bool
}

// Radio is one option of a radio group.
func Radio[T comparable](c *ui.Context, p RadioProps[T]) ui.Element {
	t := theme.T(c)
	e := ui.Radio(c, p.Selected, p.Value, p.Label)
	if p.Disabled {
		e = e.Disabled(true)
	}
	return e.FontSize(t.Text.Body.Size).TextColor(t.Color.Fg.Default)
}

// SliderProps configures Slider.
type SliderProps struct {
	Value    *float64
	Min, Max float64
	Disabled bool
	A11yName string
}

// Slider is a value slider.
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

// SegmentedProps configures Segmented.
type SegmentedProps struct {
	Selected *int
	Labels   []string
	Disabled bool
	A11yName string
}

// Segmented is a row of mutually exclusive choices.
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
