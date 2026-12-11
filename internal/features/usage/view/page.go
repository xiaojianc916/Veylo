// Package view renders the usage page and the status bar badge. It draws the
// data the page's signal carries, so a frame never queries the database.
package view

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

const defaultSpan = 7

// Day is one local day's totals. Cache reads and writes count toward the
// Token reading and the heatmap, but not toward the trend's per-model line.
type Day struct {
	Day        string
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
	Calls      int
}

// ModelDay is one model's input and output tokens on one local day.
type ModelDay struct {
	Day    string
	Model  string
	Input  int
	Output int
}

// ThreadDay is one day a thread recorded a turn. The page counts a
// conversation once per window, not once per active day.
type ThreadDay struct {
	Thread string
	Day    string
}

type PageData struct {
	// Ready turns the readings that have no meaningful zero — tokens and
	// messages — into placeholders until the ledger arrives.
	Ready      bool
	Daily      []Day
	ModelDays  []ModelDay
	ThreadDays []ThreadDay
}

// Page is the usage page. Data and Span are the app-owned signals: the loader
// builds a PageData off the UI thread and sets it there, and the segmented
// control writes the window. The page only draws.
type Page struct {
	Data *ui.Signal[PageData]
	// Span is the window in days, 7 or 30.
	Span *ui.Signal[int]
	// Hover is the trend chart's column under the pointer, -1 for none.
	Hover *ui.Signal[int]
}

// NewPage returns the page with its signals made.
func NewPage(data PageData) *Page {
	return &Page{
		Data:  ui.NewSignalFunc(data, nil),
		Span:  ui.NewSignal(defaultSpan),
		Hover: ui.NewSignal(-1),
	}
}

// ensure makes the signals a zero Page lacks, so a struct literal works as
// well as NewPage.
func (p *Page) ensure() {
	if p.Data == nil {
		p.Data = ui.NewSignalFunc(PageData{}, nil)
	}
	if p.Span == nil {
		p.Span = ui.NewSignal(defaultSpan)
	}
	if p.Hover == nil {
		p.Hover = ui.NewSignal(-1)
	}
}

// View uses the settings page frame so the usage page lines up with the rest
// of settings.
func (p *Page) View() {
	p.ensure()
	pattern.SettingsPage(pattern.SettingsPageProps{
		Title: locales.UsageTitle(),
		Body:  p.Body,
	})
}

// Body renders the groups without the page frame, so the settings usage
// section can embed them in its own column.
func (p *Page) Body() {
	p.ensure()
	ui.Dynamic(func() {
		p.body(p.Data.Get(), p.Span.Get())
	})
}

func (p *Page) body(data PageData, span int) {
	activity := analyze(data, span, time.Now())
	ui.Column().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
		p.overview(activity, span)
		p.heatmap(activity)
		p.trend(activity)
	})
}

// group is one titled settings card: the small muted header, an optional
// control at its end, and the card under it.
func group(title string, action func(), build func()) {
	t := theme.T()
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		header := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.PaddingRight(15))
		header.Children(func() {
			comp.Text(comp.TextProps{
				Text: strings.ToUpper(title), Style: token.TextStyle{
					Size: 11, LineHeight: 1.35, Weight: 600,
				}, Color: t.Color.Fg.Muted,
			}).Style(s.Grow(1), s.LetterSpacing(0.44))
			if action != nil {
				action()
			}
		})
		ui.Column().Style(
			s.Width(s.Fill), s.Background(t.Color.Bg.Surface), s.Radius(10),
			s.BorderWidth(1), s.BorderColor(t.Color.Border.Card), s.Overflow(s.Clip),
		).Children(build)
	})
}

type metric struct {
	label      string
	value      string
	long       bool
	unrecorded bool
}

func (p *Page) overview(activity overview, span int) {
	metrics := []metric{
		{locales.UsageTokenUsage(), formatTokens(activity.tokens), false, !activity.ready},
		{locales.UsageThreads(), strconv.Itoa(activity.threads), false, false},
		{locales.UsageMessages(), strconv.Itoa(activity.messages), false, !activity.ready},
		{locales.UsageActiveDays(), strconv.Itoa(activity.activeDays), false, false},
		{locales.UsageStreak(), strconv.Itoa(activity.streak), false, false},
		{locales.UsageTopModel(), activity.topModel, true, activity.topModel == ""},
	}
	group(locales.UsageOverview(), func() { p.segmented(span) }, func() {
		grid := ui.Box().Style(
			s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))),
		)
		grid.Children(func() {
			for index, m := range metrics {
				p.metric(index, m)
			}
		})
	})
}

// metric is one cell of the overview grid: its label and its reading, with the
// hairlines that separate the three columns and the two rows. The lines live
// inside the cell, inset as the card's dividers are.
func (p *Page) metric(index int, m metric) {
	t := theme.T()
	cell := ui.Column().Style(
		s.Position(s.Relative), s.Padding(12, 14), s.Gap(4), s.MinWidth(0),
	)
	cell.Children(func() {
		if index%3 != 0 {
			ui.Box().Style(
				s.Position(s.Absolute), s.Left(0), s.Top(14), s.Bottom(14),
				s.Width(1), s.Background(t.Color.Border.Divider),
			)
		}
		if index >= 3 {
			ui.Box().Style(
				s.Position(s.Absolute), s.Top(0), s.Left(14), s.Right(14),
				s.Height(1), s.Background(t.Color.Border.Divider),
			)
		}
		value := m.value
		if m.unrecorded {
			value = "—"
		}
		comp.Text(comp.TextProps{Text: m.label, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		style := token.TextStyle{Size: 22, LineHeight: 1.3, Weight: 550, Family: token.UIFont}
		maxLines := 0
		if m.long {
			style.Size, style.LineHeight = 14, 1.4
			maxLines = 2
		}
		if m.unrecorded {
			style.Weight = 400
		}
		color := t.Color.Fg.Default
		if m.unrecorded {
			color = t.Color.Fg.Disabled
		}
		comp.Text(comp.TextProps{Text: value, Style: style, Color: color, MaxLines: maxLines}).
			Style(s.FontFeatures("tnum"))
	})
}

// segmented is the overview's window control: a pill track and one pill per
// option, the chosen option raised on the card face.
func (p *Page) segmented(span int) {
	t := theme.T()
	track, thumb := segmentedFaces(t)
	row := ui.Box().Style(
		s.Columns(s.Repeat(2, s.Fr(1))),
		s.Padding(3), s.Radius(t.Radius.Pill), s.Background(track),
	)
	row.Children(func() {
		p.segmentedOption(span, 7, locales.UsageSpan7(), thumb)
		p.segmentedOption(span, 30, locales.UsageSpan30(), thumb)
	})
}

func (p *Page) segmentedOption(span, days int, label string, thumb s.Color) {
	t := theme.T()
	selected := span == days
	style := []s.Attr{
		s.Padding(5, 12), s.Radius(t.Radius.Pill), s.FontSize(12), s.LineHeight(1.2),
	}
	color := t.Color.Fg.Muted
	if selected {
		color = t.Color.Fg.Default
		style = append(style, s.Background(thumb),
			s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.24)}))
	}
	btn := ui.ButtonBase().Style(style...).Label(label)
	btn.Children(func() {
		comp.Text(comp.TextProps{
			Text: label, Color: color, Style: token.TextStyle{
				Size: 12, LineHeight: 1.2, Weight: 400,
			},
		})
	})
	btn.OnClick(func() {
		if p.Span.Peek() == days {
			return
		}
		p.Span.Set(days)
		p.Hover.Set(-1)
	})
}

// ruleColor is the chart ink on a usage card. The reference's dark charts draw
// their dividers as white at 16% — the card divider's own ink — which on the
// card's #232323 face reads as #464646, a step lighter than the surface. The
// settings rows' dividers are a separate, flat #353535.
func ruleColor(t *token.Set) s.Color {
	if t.Appearance == token.Dark {
		return s.RGBA(255, 255, 255, 0.16).Over(t.Color.Bg.Surface)
	}
	return t.Color.Border.Divider
}

// tooltipFaces are the reference's bubbles: light inverts the interface
// (dark surface, light ink), while dark steps below the card to a recessed
// near-black with the interface's foreground on it.
func tooltipFaces(t *token.Set) (surface, ink s.Color) {
	if t.Appearance == token.Dark {
		return s.Hex("#121212"), t.Color.Fg.Default
	}
	return t.Color.Fg.Default, t.Color.Bg.Canvas
}

// segmentedFaces returns the track and thumb of the segmented control. The
// reference raises both a step on the settings background in dark mode, so the
// selected option reads as a card face rather than the track's own gray.
func segmentedFaces(t *token.Set) (track, thumb s.Color) {
	if t.Appearance == token.Dark {
		return s.Hex("#2e2e2e"), s.Hex("#424242")
	}
	return t.Color.Bg.Surface.Mix(t.Color.Border.Divider, 0.30), t.Color.Bg.Surface
}

// StatusBadge is the status bar's today total. Tokens is the app-owned signal:
// the usage module publishes each recorded turn to it.
type StatusBadge struct {
	Tokens  *ui.Signal[contract.TokenUsage]
	OnClick func()
}

func (b *StatusBadge) View() ui.Element {
	t := theme.T()
	if b.Tokens == nil {
		b.Tokens = ui.NewSignal(contract.TokenUsage{})
	}
	tokens := b.Tokens
	badge := ui.ButtonBase().Style(s.Height(t.Size.HitTarget), s.Padding(0, t.Space.Px6), s.Radius(t.Space.Px4),
		s.TextColor(t.Color.Fg.Muted),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.Pressed(s.Background(t.Color.State.Pressed)),
	)
	badge.Children(func() {
		comp.Icon(comp.IconProps{Name: icon.Chart, Size: t.Size.IconSM})
		ui.Dynamic(func() {
			comp.Text(comp.TextProps{Text: badgeLabel(tokens.Get()), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
		})
	})
	badge.Label(func() string { return badgeLabel(tokens.Get()) })
	if b.OnClick != nil {
		badge.OnClick(b.OnClick)
	}
	return badge
}

// badgeLabel reads the total in a binding, so the accessible name and the text
// follow it.
func badgeLabel(usage contract.TokenUsage) string {
	return locales.UsageTodayBadge(formatTokens(usage.InputTokens + usage.OutputTokens))
}
