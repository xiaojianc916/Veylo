package token

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type Appearance uint8

const (
	Light Appearance = iota
	Dark
)

func (a Appearance) String() string {
	if a == Dark {
		return "dark"
	}
	return "light"
}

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
	Solid        s.Color
	SolidHover   s.Color
	SolidPressed s.Color
	OnSolid      s.Color

	Subtle      s.Color
	SubtleHover s.Color
	Fg          s.Color
	Border      s.Color
}

// BgColors are the surfaces the interface is built on.
type BgColors struct {
	Canvas  s.Color // the window / main content card
	Surface s.Color // panes and cards above the canvas
	Raised  s.Color // menus, popovers, floating cards
	Input   s.Color // text fields and the composer card
	Sunken  s.Color // inset shelves, user bubbles, code wells
	Shelf   s.Color // the strip tucked under the composer
	Chrome  s.Color // title bar and sidebar
	Overlay s.Color // panels over content, dock surfaces
	Inverse s.Color // tooltips and toasts
	// InputHover is the hover face of a control on the composer card: the
	// plus, the posture and the model chips share it. It is an opaque value,
	// not a translucent overlay, because it sits on the card's solid fill.
	InputHover s.Color
}

// FgColors are the text colors.
type FgColors struct {
	Default   s.Color
	Muted     s.Color
	Subtle    s.Color
	Disabled  s.Color
	OnAccent  s.Color
	OnInverse s.Color
	Link      s.Color
	// Model and ModelBand are the composer's model chip: they stay quieter
	// than body text so the chip reads as metadata.
	Model     s.Color
	ModelBand s.Color
}

// BorderColors are hairline and framing colors.
type BorderColors struct {
	Default s.Color
	Subtle  s.Color
	Strong  s.Color
	Focus   s.Color
	// Card frames settings and content cards; Divider is the inset rule
	// between rows.
	Card    s.Color
	Divider s.Color
}

// ModelColors are the model selector's own palette. The level ink, the rail
// fill and the thumb's white face are the reference's fixed values: they do
// not follow the window accent, so borrowing the desktop accent cannot
// recolor the selector's blue. The light and dark sets only swap the quiet
// inks and the rail face, which sit on the card.
type ModelColors struct {
	// Level inks the reasoning level in the card and fills the rail.
	Level s.Color
	// Name inks the model name under the level; Quiet inks the chevron.
	Name  s.Color
	Quiet s.Color
	// RailFace is the unfilled track and Dot separates the levels on it.
	RailFace s.Color
	Dot      s.Color
	// PassedDot is the white dot on the filled track; Thumb is the knob.
	PassedDot s.Color
	Thumb     s.Color
	ThumbEdge s.Color
	// ThumbLift colors the shadow that seats the thumb on the rail.
	ThumbLift s.Color
	// PanelEdge, PanelSeat and PanelLift frame the card and seat it: a 1 DIP
	// seat and the wider lift under it, as the reference's two-shadow stack.
	PanelEdge s.Color
	PanelSeat s.Color
	PanelLift s.Color
}

// MenuColors are a menu card's material. A menu is an opaque card that opens
// against a control, unlike the glass popover surface: its face, hover and
// edge come from the reference's menu values, and its three inks are the
// popup family's ink, icon and label.
type MenuColors struct {
	Surface s.Color
	Hover   s.Color
	Border  s.Color
	// Line is the rule between groups of a card and its own divider.
	Line  s.Color
	Ink   s.Color
	Icon  s.Color
	Label s.Color
}

// StateColors are the translucent overlays that communicate interaction
// state. They are meant to be drawn over a background, not used as fills of
// their own.
type StateColors struct {
	Hover            s.Color
	Pressed          s.Color
	Selected         s.Color
	SelectedInactive s.Color
}

// Colors is the semantic color set.
type Colors struct {
	Bg        BgColors
	Fg        FgColors
	Border    BorderColors
	Model     ModelColors
	Menu      MenuColors
	Accent    Role
	Danger    Role
	Warning   Role
	Success   Role
	Info      Role
	State     StateColors
	Selection s.Color
	Scrim     s.Color
	Scrollbar s.Color
	// Alert is the ink for irreversible or dangerous choices, such as the
	// composer's full-access posture. It is stronger than Warning.Fg and reads
	// the same in both appearances.
	Alert s.Color
	// AccentIdle is the fill of a disabled accent control, such as the send
	// button before there is anything to send.
	AccentIdle s.Color
	// CloseHover is the fill of the title bar's close control under the pointer.
	// It is chrome, not a status ink: platform close red in both appearances.
	CloseHover s.Color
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
	Micro      TextStyle // menu and palette details, group headings
	Label      TextStyle // control labels, secondary headings
	Body       TextStyle // interface default
	BodyStrong TextStyle // emphasized interface text
	Prose      TextStyle // message content
	Title      TextStyle // panel titles
	Heading    TextStyle // page headings
	PageTitle  TextStyle // settings and content page titles
	// ModelLevel and ModelName are the model picker's two lines: the level
	// above the model name. They are roles so the text scale reaches them.
	ModelLevel TextStyle
	ModelName  TextStyle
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

type Sizes struct {
	ControlSM float32
	ControlMD float32
	ControlLG float32
	IconSM    float32
	IconMD    float32
	IconLG    float32
	HitTarget float32 // the smallest clickable area
}

type BorderWidths struct {
	// Hairline is one device pixel, as a width in DIPs: the resolver divides
	// one by the window's pixel scale. It is what a border or a rule is drawn
	// with, so a 150% display does not turn every line into two pixels.
	Hairline float32
	Default  float32
	Strong   float32
}

type Shadow struct {
	X, Y, Blur, Spread float32
	Color              s.Color
}

// Elevations are the four shadow levels. Flat has no shadow.
type Elevations struct {
	Flat    Shadow
	Raised  Shadow
	Overlay Shadow
	Modal   Shadow
}

type Motion struct {
	Fast, Base, Slow                 time.Duration
	Standard, Emphasized, Decelerate ui.Easing
}

type Syntax struct {
	Background       s.Color
	InlineBackground s.Color
	Foreground       s.Color
	Keyword          s.Color
	String           s.Color
	Number           s.Color
	Comment          s.Color
	Function         s.Color
	Type             s.Color
	Variable         s.Color
	Operator         s.Color
	Punctuation      s.Color
	Tag              s.Color
	Attribute        s.Color
	Constant         s.Color
	Heading          s.Color
	Link             s.Color
}

type DiffColors struct {
	AddBg   s.Color
	DelBg   s.Color
	AddFg   s.Color
	DelFg   s.Color
	AddWord s.Color
	DelWord s.Color
	Gutter  s.Color
}

type ANSI struct {
	Black, Red, Green, Yellow, Blue, Magenta, Cyan, White s.Color
	BrightBlack, BrightRed, BrightGreen, BrightYellow     s.Color
	BrightBlue, BrightMagenta, BrightCyan, BrightWhite    s.Color
	Foreground, Background, Cursor                        s.Color
}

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
