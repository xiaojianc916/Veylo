// Package view renders scheduled automations and their editor. It reads the
// signals the feature Model owns and calls back into the feature for changes.
package view

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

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

// Form is the editor's state. The signals live as long as the Model, so the
// fields keep what the user typed while the page mounts and unmounts.
type Form struct {
	ID        *ui.Signal[string]
	Title     *ui.Signal[string]
	Prompt    *ui.Signal[string]
	Workspace *ui.Signal[string]
	// Schedule is 0 for interval, 1 for daily.
	Schedule  *ui.Signal[int]
	Interval  *ui.Signal[string]
	DailyTime *ui.Signal[string]
	// Mode is an index into ModeOptions.
	Mode *ui.Signal[int]
}

// FormValues is a plain snapshot of the editor, for reading and writing it
// without touching the signals.
type FormValues struct {
	ID        string
	Title     string
	Prompt    string
	Workspace string
	Schedule  int
	Interval  string
	DailyTime string
	Mode      int
}

// NewForm returns a Form with its signals made.
func NewForm() *Form {
	f := &Form{}
	f.ensure()
	return f
}

func (f *Form) ensure() {
	if f.ID == nil {
		f.ID = ui.NewSignal("")
	}
	if f.Title == nil {
		f.Title = ui.NewSignal("")
	}
	if f.Prompt == nil {
		f.Prompt = ui.NewSignal("")
	}
	if f.Workspace == nil {
		f.Workspace = ui.NewSignal("")
	}
	if f.Schedule == nil {
		f.Schedule = ui.NewSignal(0)
	}
	if f.Interval == nil {
		f.Interval = ui.NewSignal("")
	}
	if f.DailyTime == nil {
		f.DailyTime = ui.NewSignal("")
	}
	if f.Mode == nil {
		f.Mode = ui.NewSignal(0)
	}
}

// SetValues loads the editor from a snapshot. Call it on the UI thread before
// showing the form.
func (f *Form) SetValues(v FormValues) {
	f.ensure()
	f.ID.Set(v.ID)
	f.Title.Set(v.Title)
	f.Prompt.Set(v.Prompt)
	f.Workspace.Set(v.Workspace)
	f.Schedule.Set(v.Schedule)
	f.Interval.Set(v.Interval)
	f.DailyTime.Set(v.DailyTime)
	f.Mode.Set(v.Mode)
}

// Values returns the editor's current contents.
func (f *Form) Values() FormValues {
	f.ensure()
	return FormValues{
		ID: f.ID.Peek(), Title: f.Title.Peek(), Prompt: f.Prompt.Peek(),
		Workspace: f.Workspace.Peek(), Schedule: f.Schedule.Peek(),
		Interval: f.Interval.Peek(), DailyTime: f.DailyTime.Peek(), Mode: f.Mode.Peek(),
	}
}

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

// Model is the automations page. The app owns it and writes its signals on the
// UI thread; the view only reads them.
type Model struct {
	Jobs    *ui.Signal[[]Job]
	Error   *ui.Signal[string]
	Message *ui.Signal[string]
	// FormOpen shows the editor in place of the New button.
	FormOpen *ui.Signal[bool]
	Form     *Form

	OnNew     func()
	OnEdit    func(job Job)
	OnToggle  func(id string, enabled bool)
	OnRun     func(id string)
	OnDelete  func(id string)
	OnSave    func(form FormValues)
	OnCancel  func()
	OnDismiss func()
}

// NewModel returns a Model with its signals made.
func NewModel() *Model {
	m := &Model{Form: NewForm()}
	m.ensure()
	return m
}

// ensure makes the signals a zero Model lacks, so a struct literal works as
// well as NewModel.
func (m *Model) ensure() {
	if m.Jobs == nil {
		m.Jobs = ui.NewSignalFunc([]Job(nil), nil)
	}
	if m.Error == nil {
		m.Error = ui.NewSignal("")
	}
	if m.Message == nil {
		m.Message = ui.NewSignal("")
	}
	if m.FormOpen == nil {
		m.FormOpen = ui.NewSignal(false)
	}
	if m.Form == nil {
		m.Form = NewForm()
	}
	m.Form.ensure()
}

func (m *Model) Page() {
	m.ensure()
	t := theme.T()
	formOpen := m.FormOpen
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		header := ui.Row().Style(s.Padding(t.Space.Px16, t.Space.Px24), s.Gap(t.Space.Px8), s.Align(s.Center))
		header.Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(t.Space.Px2)).Children(func() {
				comp.Text(comp.TextProps{Text: locales.AutoPageTitle(), Style: t.Text.Heading, Color: t.Color.Fg.Default})
				comp.Text(comp.TextProps{
					Text:  locales.AutoPageDesc(),
					Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
			})
			ui.Show(func() bool { return !formOpen.Get() }, func() {
				btn := comp.Button(comp.ButtonProps{Label: locales.AutoNew(), Icon: icon.Plus, Variant: comp.Primary})
				btn.OnClick(func() {
					if m.OnNew != nil {
						m.OnNew()
					}
				})
			})
		})
		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Percent(100)), s.MaxWidth(860), s.Margin(0, s.AutoMargin), s.Padding(0, t.Space.Px24, t.Space.Px24, t.Space.Px24), s.Gap(t.Space.Px12)).Children(func() {
				m.banners()
				ui.Show(func() bool { return formOpen.Get() }, m.form)
				ui.Show(func() bool { return len(m.Jobs.Get()) == 0 && !formOpen.Get() }, func() {
					pattern.EmptyState(pattern.EmptyStateProps{
						Icon: icon.Clock, Title: locales.AutoEmptyTitle(),
						Description: locales.AutoEmptyDesc(),
					})
				})
				ui.For(m.Jobs, func(job Job) string { return job.ID }, func(job Job) {
					m.jobCard(job)
				})
			})
		})
	})
}

// banners shows the save confirmation and the last error. The text follows its
// signal, so dismissing and showing a new message need no rebuild of the page.
func (m *Model) banners() {
	ui.Dynamic(func() {
		if message := m.Message.Get(); message != "" {
			pattern.Banner(pattern.BannerProps{
				Title: locales.AutoSaved(), Text: message, Tone: comp.RoleSuccess, OnDismiss: m.OnDismiss,
			})
		}
		if problem := m.Error.Get(); problem != "" {
			pattern.Banner(pattern.BannerProps{
				Title: locales.AutoCannotContinue(), Text: problem, Tone: comp.RoleDanger, OnDismiss: m.OnDismiss,
			})
		}
	})
}

func (m *Model) jobCard(job Job) {
	t := theme.T()
	card := ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space.Px6), s.Padding(t.Space.Px12), s.Radius(t.Radius.Card), s.Background(t.Color.Bg.Surface), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default))
	card.Children(func() {
		head := ui.Row().Style(s.Gap(t.Space.Px8), s.Align(s.Center))
		head.Children(func() {
			comp.Text(comp.TextProps{Text: job.Title, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default}).Style(s.Grow(1))
			comp.Badge(comp.BadgeProps{Label: scheduleLabel(job), Tone: comp.RoleAccent})
			if job.Enabled {
				comp.Badge(comp.BadgeProps{Label: locales.AutoEnabled(), Tone: comp.RoleSuccess})
			} else {
				comp.Badge(comp.BadgeProps{Label: locales.AutoPaused(), Tone: comp.RoleNeutral})
			}
			// The switch owns the row's copy of the enabled flag: it is made
			// with the row, and the row is made anew when the job changes.
			on := ui.NewSignal(job.Enabled)
			sw := ui.Switch(on, "").Label("Enable " + job.Title)
			sw.OnChange(func() {
				if m.OnToggle != nil {
					m.OnToggle(job.ID, on.Peek())
				}
			})
		})
		ui.Row().Style(s.Gap(t.Space.Px8), s.Align(s.Center)).Children(func() {
			comp.Text(comp.TextProps{
				Text:  locales.AutoWorkspaceLine(job.Workspace, modeLabel(job.Mode)),
				Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
			}).Style(s.Grow(1), s.MaxLines(1))
			comp.Text(comp.TextProps{
				Text:  runTimes(job),
				Style: t.Text.Caption, Color: t.Color.Fg.Muted,
			})
		})
		ui.Row().Style(s.Gap(t.Space.Px6)).Children(func() {
			run := comp.Button(comp.ButtonProps{Label: locales.AutoRunNow(), Icon: icon.Play, Variant: comp.Secondary, Size: comp.SizeSM})
			run.OnClick(func() {
				if m.OnRun != nil {
					m.OnRun(job.ID)
				}
			})
			edit := comp.Button(comp.ButtonProps{Label: locales.AutoEdit(), Icon: icon.Pencil, Variant: comp.Ghost, Size: comp.SizeSM})
			edit.OnClick(func() {
				if m.OnEdit != nil {
					m.OnEdit(job)
				}
			})
			del := comp.Button(comp.ButtonProps{Label: locales.AutoDelete(), Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM})
			del.OnClick(func() {
				if m.OnDelete != nil {
					m.OnDelete(job.ID)
				}
			})
		})
	})
}

func (m *Model) form() {
	f := m.Form
	t := theme.T()
	card := ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space.Px8), s.Padding(t.Space.Px16), s.Radius(t.Radius.Card), s.Background(t.Color.Bg.Surface), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default))
	card.Children(func() {
		ui.Dynamic(func() {
			title := locales.AutoNew()
			if f.ID.Get() != "" {
				title = locales.AutoEditTitle()
			}
			comp.Text(comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		})
		comp.Text(comp.TextProps{Text: locales.AutoFieldTitle(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Input(comp.InputProps{Value: f.Title, Placeholder: locales.AutoTitlePlaceholder(), A11yName: "Title"})
		comp.Text(comp.TextProps{Text: locales.AutoFieldPrompt(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.TextArea(comp.TextAreaProps{Value: f.Prompt, Placeholder: locales.AutoPromptPlaceholder(), MinHeight: 96, A11yName: "Prompt"})
		comp.Text(comp.TextProps{Text: locales.AutoFieldWorkspace(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Input(comp.InputProps{Value: f.Workspace, Placeholder: "/path/to/project", A11yName: "Workspace"})
		comp.Text(comp.TextProps{Text: locales.AutoFieldSchedule(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Segmented(comp.SegmentedProps{Selected: f.Schedule, Labels: []string{locales.AutoEveryInterval(), locales.AutoDaily()}, A11yName: "Schedule"})
		schedule := f.Schedule
		ui.Show(func() bool { return schedule.Get() == 0 }, func() {
			comp.Text(comp.TextProps{Text: locales.AutoIntervalHelp(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			comp.Input(comp.InputProps{Value: f.Interval, Placeholder: "60", A11yName: "Interval"})
		}, func() {
			comp.Text(comp.TextProps{Text: locales.AutoDailyTimeHelp(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			comp.Input(comp.InputProps{Value: f.DailyTime, Placeholder: "09:00", A11yName: "Daily time"})
		})
		comp.Text(comp.TextProps{Text: locales.AutoFieldMode(), Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Select(comp.SelectProps[int]{
			Selected: f.Mode,
			Options: []comp.Option[int]{
				{Value: 0, Label: locales.AutoModePlan()}, {Value: 1, Label: locales.AutoModeAsk()},
				{Value: 2, Label: locales.AutoModeAutoEdit()}, {Value: 3, Label: locales.AutoModeAuto()},
			},
			A11yName: "Mode",
		})
		ui.Row().Style(s.Gap(t.Space.Px6)).Children(func() {
			cancel := comp.Button(comp.ButtonProps{Label: locales.AutoCancel(), Variant: comp.Ghost})
			cancel.OnClick(func() {
				if m.OnCancel != nil {
					m.OnCancel()
				}
			})
			save := comp.Button(comp.ButtonProps{Label: locales.AutoSave(), Variant: comp.Primary})
			save.OnClick(func() {
				if m.OnSave != nil {
					m.OnSave(f.Values())
				}
			})
		})
	})
}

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
		parts = append(parts, locales.AutoLastRun(formatTime(job.LastRunAt)))
	}
	if job.Enabled && !job.NextRunAt.IsZero() {
		parts = append(parts, locales.AutoNextRun(formatTime(job.NextRunAt)))
	}
	if job.RunCount > 0 {
		parts = append(parts, locales.AutoRunCount(fmt.Sprint(job.RunCount)))
	}
	if len(parts) == 0 {
		return locales.AutoNeverRun()
	}
	return strings.Join(parts, " · ")
}

// formatTime writes a schedule's time in the locale's own date and time
// pattern, as CLDR defines it.
func formatTime(t time.Time) string {
	return i18n.FormatDate(i18n.Locale(), t, i18n.DateOptions{Date: i18n.ShortStyle, Time: i18n.ShortStyle})
}
