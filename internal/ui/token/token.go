package token

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Appearance is one of the two looks a theme variant provides.
type Appearance uint8

const (
	Light Appearance = iota
	Dark
)

// String returns "light" or "dark".
func (a Appearance) String() string {
	if a == Dark {
		return "dark"
	}
	return "light"
}

// Contrast is the high-contrast variant of a theme.
type Contrast uint8

const (
	Normal Contrast = iota
	High
)

// FontFamily selects one of the theme's two families.
type FontFamily uint8

const (
	UIFont FontFamily = iota
	CodeFont
)

// Role is the complete set of colors for one status hue. Components use a
// role as a unit, which keeps pairings like "solid fill + on-solid text" from
// being mixed up.
type Role struct {
	Solid        ui.Color
	SolidHover   ui.Color
	SolidPressed ui.Color
	OnSolid      ui.Color

	Subtle      ui.Color
	SubtleHover ui.Color
	Fg          ui.Color
	Border      ui.Color
}

// BgColors are the surfaces the interface is built on.
type BgColors struct {
	Canvas  ui.Color // the window / main content card
	Surface ui.Color // panes and cards above the canvas
	Raised  ui.Color // menus, popovers, floating cards
	Input   ui.Color // text fields and the composer card
	Sunken  ui.Color // inset shelves, user bubbles, code wells
	Shelf   ui.Color // the strip tucked under the composer
	Chrome  ui.Color // title bar and sidebar
	Overlay ui.Color // panels over content, dock surfaces
	Inverse ui.Color // tooltips and toasts
}

// FgColors are the text colors.
type FgColors struct {
	Default   ui.Color
	Muted     ui.Color
	Subtle    ui.Color
	Disabled  ui.Color
	OnAccent  ui.Color
	OnInverse ui.Color
	Link      ui.Color
	// Model and ModelBand are the composer's model chip: the model name and
	// its reasoning level. They stay quieter than body text so the chip reads
	// as metadata.
	Model     ui.Color
	ModelBand ui.Color
}

// BorderColors are hairline and framing colors.
type BorderColors struct {
	Default ui.Color
	Subtle  ui.Color
	Strong  ui.Color
	Focus   ui.Color
	// Card frames settings and content cards; Divider is the inset rule
	// between rows.
	Card    ui.Color
	Divider ui.Color
}

// StateColors are the translucent overlays that communicate interaction
// state. They are meant to be drawn over a background, not used as fills of
// their own.
type StateColors struct {
	Hover            ui.Color
	Pressed          ui.Color
	Selected         ui.Color
	SelectedInactive ui.Color
}

// Colors is the semantic color set.
type Colors struct {
	Bg        BgColors
	Fg        FgColors
	Border    BorderColors
	Accent    Role
	Danger    Role
	Warning   Role
	Success   Role
	Info      Role
	State     StateColors
	Selection ui.Color
	Scrim     ui.Color
	Scrollbar ui.Color
	// Alert is the ink for irreversible or dangerous choices, such as the
	// composer's full-access posture. It is stronger than Warning.Fg, which is
	// a text-on-subtle color, and reads the same in both appearances.
	Alert ui.Color
	// AccentIdle is the fill of a disabled accent control, such as the send
	// button before there is anything to send.
	AccentIdle ui.Color
	// CloseHover is the fill of the title bar's close control under the pointer.
	// It is chrome rather than a status role: the platform's close red stays the
	// same in both appearances and is never reused as an ink.
	CloseHover ui.Color
}

// TextStyle is one typographic role.
type TextStyle struct {
	Size       float32
	LineHeight float32
	Weight     int
	Family     FontFamily
	Tracking   float32 // extra spacing in DIPs per character; 0 is none
}

// TextStyles are the typographic roles. Components pick one by purpose,
// never by size.
type TextStyles struct {
	Caption    TextStyle // metadata, timestamps
	Label      TextStyle // control labels, secondary headings
	Body       TextStyle // interface default
	BodyStrong TextStyle // emphasized interface text
	Prose      TextStyle // message content
	Title      TextStyle // panel titles
	Heading    TextStyle // page headings
	PageTitle  TextStyle // settings and content page titles
	Code       TextStyle // code blocks
	CodeInline TextStyle // inline code
}

// Space is the spacing scale, in DIPs. Names are the values; components use
// them instead of writing numbers.
type Space struct {
	Px0  float32
	Px2  float32
	Px4  float32
	Px6  float32
	Px8  float32
	Px12 float32
	Px16 float32
	Px20 float32
	Px24 float32
	Px32 float32
	Px40 float32
	Px48 float32
	Px64 float32
}

// Radii are the corner radii by role.
type Radii struct {
	Control float32 // inputs, buttons, small surfaces
	Card    float32 // cards and menus
	Panel   float32 // the main content card and dialogs
	Pill    float32 // fully rounded
}

// Sizes are control and icon sizes.
type Sizes struct {
	ControlSM float32
	ControlMD float32
	ControlLG float32
	IconSM    float32
	IconMD    float32
	IconLG    float32
	HitTarget float32 // the smallest clickable area
}

// BorderWidths are hairline widths.
type BorderWidths struct {
	Default float32
	Strong  float32
}

// Shadow is one elevation.
type Shadow struct {
	X, Y, Blur, Spread float32
	Color              ui.Color
}

// Elevations are the four shadow levels. Flat has no shadow.
type Elevations struct {
	Flat    Shadow
	Raised  Shadow
	Overlay Shadow
	Modal   Shadow
}

// Motion holds durations and easing for animation.
type Motion struct {
	Fast, Base, Slow                 time.Duration
	Standard, Emphasized, Decelerate ui.Easing
}

// Syntax colors code.
type Syntax struct {
	Background       ui.Color
	InlineBackground ui.Color
	Foreground       ui.Color
	Keyword          ui.Color
	String           ui.Color
	Number           ui.Color
	Comment          ui.Color
	Function         ui.Color
	Type             ui.Color
	Variable         ui.Color
	Operator         ui.Color
	Punctuation      ui.Color
	Tag              ui.Color
	Attribute        ui.Color
	Constant         ui.Color
	Heading          ui.Color
	Link             ui.Color
}

// DiffColors color diffs.
type DiffColors struct {
	AddBg   ui.Color
	DelBg   ui.Color
	AddFg   ui.Color
	DelFg   ui.Color
	AddWord ui.Color
	DelWord ui.Color
	Gutter  ui.Color
}

// ANSI is a terminal palette.
type ANSI struct {
	Black, Red, Green, Yellow, Blue, Magenta, Cyan, White ui.Color
	BrightBlack, BrightRed, BrightGreen, BrightYellow     ui.Color
	BrightBlue, BrightMagenta, BrightCyan, BrightWhite    ui.Color
	Foreground, Background, Cursor                        ui.Color
}

// Families are the resolved font families.
type Families struct {
	UI   string
	Code string
}

// Set is every semantic token for one appearance and contrast level. It is
// immutable once resolved; components read it, nothing writes it.
type Set struct {
	// ID is the theme ID the set came from.
	ID         string
	Appearance Appearance
	Contrast   Contrast
	Fonts      Families

	Color     Colors
	Text      TextStyles
	Space     Space
	Radius    Radii
	Size      Sizes
	Border    BorderWidths
	Elevation Elevations
	Motion    Motion
	Syntax    Syntax
	Diff      DiffColors
	Terminal  ANSI
}
