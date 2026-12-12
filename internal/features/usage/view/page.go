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

type Day struct {
	Day        string
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
	Calls      int
}

type ModelDay struct {
	Day    string
	Model  string
	Input  int
	Output int
}

type ThreadDay struct {
	Thread string
	Day    string
}

type PageData struct {
	Ready      bool
	Daily      []Day
	ModelDays  []ModelDay
	ThreadDays []ThreadDay
}

type Page struct {
	Data  *ui.Signal[PageData]
	Span  *ui.Signal[int]
	Hover *ui.Signal[int]
}

func NewPage(data PageData) *Page {
	return &Page{
		Data:  ui.NewSignalFunc(data, nil),
		Span:  ui.NewSignal(defaultSpan),
		Hover: ui.NewSignal(-1),
	}
}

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

func (p *Page) View() {
	p.ensure()
	pattern.SettingsPage(pattern.SettingsPageProps{
		Title: locales.UsageTitle(),
		Body:  p.Body,
	})
}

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

func ruleColor(t *token.Set) s.Color {
	if t.Appearance == token.Dark {
		return s.RGBA(255, 255, 255, 0.16).Over(t.Color.Bg.Surface)
	}
	return t.Color.Border.Divider
}

func tooltipFaces(t *token.Set) (surface, ink s.Color) {
	if t.Appearance == token.Dark {
		return s.Hex("#121212"), t.Color.Fg.Default
	}
	return t.Color.Fg.Default, t.Color.Bg.Canvas
}

func segmentedFaces(t *token.Set) (track, thumb s.Color) {
	if t.Appearance == token.Dark {
		return s.Hex("#2e2e2e"), s.Hex("#424242")
	}
	return t.Color.Bg.Surface.Mix(t.Color.Border.Divider, 0.30), t.Color.Bg.Surface
}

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

func badgeLabel(usage contract.TokenUsage) string {
	return locales.UsageTodayBadge(formatTokens(usage.InputTokens + usage.OutputTokens))
}
