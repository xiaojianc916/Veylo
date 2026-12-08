package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/theme"
)

type InputProps struct {
	Value       *ui.Signal[string]
	Placeholder string
	Disabled    bool
	// Invalid marks the field as failing validation.
	Invalid bool
	// A11yName names fields whose label is drawn outside.
	A11yName string
}

func Input(p InputProps) ui.Element {
	t := theme.T()
	e := ui.TextInputBase(p.Value).Placeholder(p.Placeholder)
	if p.Disabled {
		e.Element = e.Element.Disabled(true)
	}
	if p.Invalid {
		e.Element = e.Element.Invalid(true)
	}
	e.Element = e.Element.
		Style(s.MinWidth(InputWidth), s.Height(heightForSize(t, t.Size.ControlMD, t.Text.Body))).
		Style(s.Padding(0, t.Space.Px12), s.Radius(t.Radius.Control),
			s.FontSize(t.Text.Body.Size), s.FontWeight(t.Text.Body.Weight),
			s.TextColor(t.Color.Fg.Default),
			s.PlaceholderColor(t.Color.Fg.Disabled),
			s.Background(t.Color.Bg.Input),
			s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default),
			s.Hover(s.BorderColor(t.Color.Border.Strong)),
			s.FocusVisible(s.BorderColor(t.Color.Border.Focus)),
			s.Invalid(s.BorderColor(t.Color.Danger.Solid)),
			s.Disabled(s.Background(t.Color.Bg.Sunken), s.BorderColor(t.Color.Border.Subtle)),
		)
	if p.A11yName != "" {
		e.Element = e.Element.Label(p.A11yName)
	}
	return e.Element
}

type TextAreaProps struct {
	Value       *ui.Signal[string]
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

func TextArea(p TextAreaProps) ui.Element {
	t := theme.T()
	min := p.MinHeight
	if min <= 0 {
		min = t.Space.Px64 + t.Space.Px24
	}
	e := ui.TextAreaBase(p.Value).Placeholder(p.Placeholder)
	if p.Disabled {
		e.Element = e.Element.Disabled(true)
	}
	if p.Invalid {
		e.Element = e.Element.Invalid(true)
	}
	if p.Bare {
		e.Element = e.Element.Style(
			s.MinWidth(InputWidth), s.MinHeight(min), s.Padding(t.Space.Px16, t.Space.Px12, 0, t.Space.Px12),
			s.FontSize(t.Text.Body.Size), s.LineHeight(t.Text.Body.LineHeight),
			s.TextColor(t.Color.Fg.Default),
			s.PlaceholderColor(t.Color.Fg.Subtle), s.Background(s.Transparent),
			s.BorderWidth(0),
		)
	} else {
		e.Element = e.Element.Style(
			s.MinWidth(InputWidth), s.MinHeight(min), s.Padding(t.Space.Px8, t.Space.Px12), s.Radius(t.Radius.Control),
			s.FontSize(t.Text.Body.Size), s.LineHeight(t.Text.Body.LineHeight),
			s.TextColor(t.Color.Fg.Default),
			s.PlaceholderColor(t.Color.Fg.Disabled), s.Background(t.Color.Bg.Input),
			s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default),
			s.Hover(s.BorderColor(t.Color.Border.Strong)),
			s.FocusVisible(s.BorderColor(t.Color.Border.Focus), s.BorderWidth(t.Border.Strong)),
			s.Invalid(s.BorderColor(t.Color.Danger.Border)),
		)
	}
	if p.A11yName != "" {
		e.Element = e.Element.Label(p.A11yName)
	}
	return e.Element
}

type SwitchProps struct {
	On       *ui.Signal[bool]
	Disabled bool
	A11yName string
}

// Switch is a toggle. mygo draws it with the native theme's accent, which the
// resolver already set from the token set.
func Switch(p SwitchProps) ui.Element {
	// A named switch would draw the name beside its track; the settings row
	// already shows the title, so the name is only the accessible label.
	e := ui.Switch(p.On, "")
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	}
	if p.Disabled {
		e = e.Disabled(true)
	}
	return e
}

type CheckboxProps struct {
	Checked  *ui.Signal[bool]
	Label    string
	Disabled bool
}

func Checkbox(p CheckboxProps) ui.Element {
	t := theme.T()
	e := ui.Checkbox(p.Checked, p.Label).Style(s.FontSize(t.Text.Body.Size), s.TextColor(t.Color.Fg.Default))
	if p.Disabled {
		e = e.Disabled(true)
	}
	return e
}

type RadioProps[T comparable] struct {
	Selected *ui.Signal[T]
	Value    T
	Label    string
	Disabled bool
}

func Radio[T comparable](p RadioProps[T]) ui.Element {
	t := theme.T()
	e := ui.Radio(p.Selected, p.Value, p.Label).Style(s.FontSize(t.Text.Body.Size), s.TextColor(t.Color.Fg.Default))
	if p.Disabled {
		e = e.Disabled(true)
	}
	return e
}

type SliderProps struct {
	Value    *ui.Signal[float64]
	Min, Max float64
	Disabled bool
	A11yName string
}

func Slider(p SliderProps) ui.Element {
	e := ui.Slider(p.Value, p.Min, p.Max)
	if p.Disabled {
		e = e.Disabled(true)
	}
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	}
	return e
}

type SegmentedProps struct {
	Selected *ui.Signal[int]
	Labels   []string
	Disabled bool
	A11yName string
}

func Segmented(p SegmentedProps) ui.Element {
	t := theme.T()
	e := ui.Segmented(p.Selected, p.Labels...)
	if p.Disabled {
		e.Element = e.Element.Disabled(true)
	}
	if p.A11yName != "" {
		e.Element = e.Element.Label(p.A11yName)
	}
	e.Element = e.Element.Style(s.Height(heightForSize(t, t.Size.ControlSM+4, t.Text.Label)), s.Radius(t.Radius.Control))
	return e.Element
}
