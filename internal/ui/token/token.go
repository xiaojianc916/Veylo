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

type FontFamily uint8

const (
	UIFont FontFamily = iota
	CodeFont
)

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

type BgColors struct {
	Canvas     s.Color
	Surface    s.Color
	Raised     s.Color
	Input      s.Color
	Sunken     s.Color
	Shelf      s.Color
	Chrome     s.Color
	Overlay    s.Color
	Inverse    s.Color
	InputHover s.Color
}

type FgColors struct {
	Default   s.Color
	Muted     s.Color
	Subtle    s.Color
	Disabled  s.Color
	OnAccent  s.Color
	OnInverse s.Color
	Link      s.Color
	Model     s.Color
	ModelBand s.Color
}

type BorderColors struct {
	Default s.Color
	Subtle  s.Color
	Strong  s.Color
	Focus   s.Color
	Card    s.Color
	Divider s.Color
}

type ModelColors struct {
	Level     s.Color
	Name      s.Color
	Quiet     s.Color
	RailFace  s.Color
	Dot       s.Color
	PassedDot s.Color
	Thumb     s.Color
	ThumbEdge s.Color
	ThumbLift s.Color
	PanelEdge s.Color
	PanelSeat s.Color
	PanelLift s.Color
}

type MenuColors struct {
	Surface s.Color
	Hover   s.Color
	Border  s.Color
	Line    s.Color
	Ink     s.Color
	Icon    s.Color
	Label   s.Color
}

type StateColors struct {
	Hover            s.Color
	Pressed          s.Color
	Selected         s.Color
	SelectedInactive s.Color
}

type Colors struct {
	Bg         BgColors
	Fg         FgColors
	Border     BorderColors
	Model      ModelColors
	Menu       MenuColors
	Accent     Role
	Danger     Role
	Warning    Role
	Success    Role
	Info       Role
	State      StateColors
	Selection  s.Color
	Scrim      s.Color
	Scrollbar  s.Color
	Alert      s.Color
	AccentIdle s.Color
	CloseHover s.Color
}

type TextStyle struct {
	Size       float32
	LineHeight float32
	Weight     int
	Family     FontFamily
	Tracking   float32
}

type TextStyles struct {
	Caption    TextStyle
	Micro      TextStyle
	Label      TextStyle
	Body       TextStyle
	BodyStrong TextStyle
	Prose      TextStyle
	Title      TextStyle
	Heading    TextStyle
	PageTitle  TextStyle
	ModelLevel TextStyle
	ModelName  TextStyle
	Code       TextStyle
	CodeInline TextStyle
}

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

type Radii struct {
	Control float32
	Card    float32
	Panel   float32
	Pill    float32
}

type Sizes struct {
	ControlSM float32
	ControlMD float32
	ControlLG float32
	IconSM    float32
	IconMD    float32
	IconLG    float32
	HitTarget float32
}

type BorderWidths struct {
	Hairline float32
	Default  float32
	Strong   float32
}

type Shadow struct {
	X, Y, Blur, Spread float32
	Color              s.Color
}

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

type Set struct {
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
