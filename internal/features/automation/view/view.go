// Package view renders scheduled automations and their editor. It copies the
// data it draws and calls back into the feature for changes.
package view

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// Job is one automation row.
type Job struct {
	ID              string
	Title           string
	Prompt          string
	Workspace       string
	Schedule        string // interval | daily
	IntervalMinutes int
	DailyTime       string
	Mode            string
	Enabled         bool
	LastRunAt       time.Time
	NextRunAt       time.Time
	RunCount        int
}

// Form is the editor's state.
type Form struct {
	ID        string
	Title     string
	Prompt    string
	Workspace string
	// Schedule is 0 for interval, 1 for daily.
	Schedule  int
	Interval  string
	DailyTime string
	// Mode is an index into ModeOptions.
	Mode int
}

// ModeOption is one permission mode in the form's order.
type ModeOption struct {
	Value string
	Label string
}

// ModeOptions returns the permission modes in the form's order.
func ModeOptions() []ModeOption {
	return []ModeOption{
		{"plan", locales.AutoModePlan()},
		{"ask", locales.AutoModeAsk()},
		{"autoedit", locales.AutoModeAutoEdit()},
		{"auto", locales.AutoModeAuto()},
	}
}

// Model is the automations view state.
type Model struct {
	Jobs     []Job
	Loaded   bool
	Error    string
	Message  string
	FormOpen bool
	Form     Form

	OnNew     func()
	OnEdit    func(job Job)
	OnToggle  func(id string, enabled bool)
	OnRun     func(id string)
	OnDelete  func(id string)
	OnSave    func(form Form)
	OnCancel  func()
	OnDismiss func()
}

// Page renders the list and the editor.
func (m *Model) Page(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Fill().Children(func() {
		header := ui.Row(c).Padding(t.Space.Px16, t.Space.Px24).Gap(t.Space.Px8).AlignItems(ui.Center)
		header.Children(func() {
			ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
				comp.Text(c, comp.TextProps{Text: locales.AutoPageTitle(), Style: t.Text.Heading, Color: t.Color.Fg.Default})
				comp.Text(c, comp.TextProps{
					Text:  locales.AutoPageDesc(),
					Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
			})
			if !m.FormOpen {
				if btn := comp.Button(c, comp.ButtonProps{Label: locales.AutoNew(), Icon: icon.Plus, Variant: comp.Primary}); btn.Clicked() && m.OnNew != nil {
					m.OnNew()
				}
			}
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(860).Margin(0, ui.Auto).
				Padding(0, t.Space.Px24, t.Space.Px24, t.Space.Px24).Gap(t.Space.Px12).Children(func() {
				m.banners(c)
				if m.FormOpen {
					m.form(c)
				}
				if len(m.Jobs) == 0 {
					if !m.FormOpen {
						pattern.EmptyState(c, pattern.EmptyStateProps{
							Icon: icon.Clock, Title: locales.AutoEmptyTitle(),
							Description: locales.AutoEmptyDesc(),
						})
					}
					return
				}
				for _, job := range m.Jobs {
					m.jobCard(c, job)
				}
			})
		})
	})
}

func (m *Model) banners(c *ui.Context) {
	t := theme.T(c)
	if m.Message != "" {
		row := ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center)
		row.Children(func() {
			pattern.Banner(c, pattern.BannerProps{Title: locales.AutoSaved(), Text: m.Message, Tone: comp.RoleSuccess, OnDismiss: m.OnDismiss})
		})
	}
	if m.Error != "" {
		pattern.Banner(c, pattern.BannerProps{Title: locales.AutoCannotContinue(), Text: m.Error, Tone: comp.RoleDanger, OnDismiss: m.OnDismiss})
	}
}

// jobCard is one automation row.
func (m *Model) jobCard(c *ui.Context, job Job) {
	t := theme.T(c)
	card := ui.Column(c).FillWidth().Gap(t.Space.Px6).Padding(t.Space.Px12).
		Radius(t.Radius.Card).Background(t.Color.Bg.Surface).
		Border(t.Border.Default, t.Color.Border.Default)
	card.Children(func() {
		head := ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center)
		head.Children(func() {
			comp.Text(c, comp.TextProps{Text: job.Title, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default}).Grow(1)
			comp.Badge(c, comp.BadgeProps{Label: scheduleLabel(job), Tone: comp.RoleAccent})
			if job.Enabled {
				comp.Badge(c, comp.BadgeProps{Label: locales.AutoEnabled(), Tone: comp.RoleSuccess})
			} else {
				comp.Badge(c, comp.BadgeProps{Label: locales.AutoPaused(), Tone: comp.RoleNeutral})
			}
			on := job.Enabled
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: "Enable " + job.Title})
			if sw.Changed() && m.OnToggle != nil {
				m.OnToggle(job.ID, on)
			}
		})
		ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
			comp.Text(c, comp.TextProps{
				Text:  locales.AutoWorkspaceLine(job.Workspace, modeLabel(job.Mode)),
				Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
			}).Grow(1).MaxLines(1)
			comp.Text(c, comp.TextProps{
				Text:  runTimes(job),
				Style: t.Text.Caption, Color: t.Color.Fg.Muted,
			})
		})
		ui.Row(c).Gap(t.Space.Px6).Children(func() {
			run := comp.Button(c, comp.ButtonProps{Label: locales.AutoRunNow(), Icon: icon.Play, Variant: comp.Secondary, Size: comp.SizeSM})
			if run.Clicked() && m.OnRun != nil {
				m.OnRun(job.ID)
			}
			edit := comp.Button(c, comp.ButtonProps{Label: locales.AutoEdit(), Icon: icon.Pencil, Variant: comp.Ghost, Size: comp.SizeSM})
			if edit.Clicked() && m.OnEdit != nil {
				m.OnEdit(job)
			}
			del := comp.Button(c, comp.ButtonProps{Label: locales.AutoDelete(), Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM})
			if del.Clicked() && m.OnDelete != nil {
				m.OnDelete(job.ID)
			}
		})
	})
}

// form renders the create/edit editor.
func (m *Model) form(c *ui.Context) {
	t := theme.T(c)
	card := ui.Column(c).FillWidth().Gap(t.Space.Px8).Padding(t.Space.Px16).
		Radius(t.Radius.Card).Background(t.Color.Bg.Surface).
		Border(t.Border.Default, t.Color.Border.Default)
	card.Children(func() {
		title := locales.AutoNew()
		if m.Form.ID != "" {
			title = locales.AutoEditTitle()
		}
		comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		comp.Text(c, comp.TextProps{Text: locales.AutoFieldTitle(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Input(c, comp.InputProps{Value: &m.Form.Title, Placeholder: locales.AutoTitlePlaceholder(), A11yName: "Title"})
		comp.Text(c, comp.TextProps{Text: locales.AutoFieldPrompt(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.TextArea(c, comp.TextAreaProps{Value: &m.Form.Prompt, Placeholder: locales.AutoPromptPlaceholder(), MinHeight: 96, A11yName: "Prompt"})
		comp.Text(c, comp.TextProps{Text: locales.AutoFieldWorkspace(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Input(c, comp.InputProps{Value: &m.Form.Workspace, Placeholder: "/path/to/project", A11yName: "Workspace"})
		comp.Text(c, comp.TextProps{Text: locales.AutoFieldSchedule(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Segmented(c, comp.SegmentedProps{Selected: &m.Form.Schedule, Labels: []string{locales.AutoEveryInterval(), locales.AutoDaily()}, A11yName: "Schedule"})
		if m.Form.Schedule == 0 {
			comp.Text(c, comp.TextProps{Text: locales.AutoIntervalHelp(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			comp.Input(c, comp.InputProps{Value: &m.Form.Interval, Placeholder: "60", A11yName: "Interval"})
		} else {
			comp.Text(c, comp.TextProps{Text: locales.AutoDailyTimeHelp(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			comp.Input(c, comp.InputProps{Value: &m.Form.DailyTime, Placeholder: "09:00", A11yName: "Daily time"})
		}
		comp.Text(c, comp.TextProps{Text: locales.AutoFieldMode(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		mode := m.Form.Mode
		comp.Select(c, comp.SelectProps[int]{
			Selected: &mode,
			Options: []comp.Option[int]{
				{Value: 0, Label: locales.AutoModePlan()}, {Value: 1, Label: locales.AutoModeAsk()},
				{Value: 2, Label: locales.AutoModeAutoEdit()}, {Value: 3, Label: locales.AutoModeAuto()},
			},
			A11yName: "Mode",
		})
		if mode != m.Form.Mode {
			m.Form.Mode = mode
		}
		ui.Row(c).Gap(t.Space.Px6).Children(func() {
			cancel := comp.Button(c, comp.ButtonProps{Label: locales.AutoCancel(), Variant: comp.Ghost})
			if cancel.Clicked() && m.OnCancel != nil {
				m.OnCancel()
			}
			save := comp.Button(c, comp.ButtonProps{Label: locales.AutoSave(), Variant: comp.Primary})
			if save.Clicked() && m.OnSave != nil {
				m.OnSave(m.Form)
			}
		})
	})
}

// scheduleLabel renders the schedule compactly.
func scheduleLabel(job Job) string {
	if job.Schedule == "daily" {
		if job.DailyTime == "" {
			return locales.AutoDailyDefault()
		}
		return locales.AutoDailyAt(job.DailyTime)
	}
	minutes := job.IntervalMinutes
	if minutes < 5 {
		minutes = 60
	}
	if minutes%60 == 0 {
		return locales.AutoEveryHours(fmt.Sprint(minutes / 60))
	}
	return locales.AutoEveryMinutes(fmt.Sprint(minutes))
}

func modeLabel(mode string) string {
	for _, option := range ModeOptions() {
		if option.Value == mode {
			return option.Label
		}
	}
	if mode == "" {
		return locales.AutoModeAsk()
	}
	return mode
}

func runTimes(job Job) string {
	parts := []string{}
	if !job.LastRunAt.IsZero() {
		parts = append(parts, locales.AutoLastRun(job.LastRunAt.Format("01-02 15:04")))
	}
	if job.Enabled && !job.NextRunAt.IsZero() {
		parts = append(parts, locales.AutoNextRun(job.NextRunAt.Format("01-02 15:04")))
	}
	if job.RunCount > 0 {
		parts = append(parts, locales.AutoRunCount(fmt.Sprint(job.RunCount)))
	}
	if len(parts) == 0 {
		return locales.AutoNeverRun()
	}
	return strings.Join(parts, " · ")
}
