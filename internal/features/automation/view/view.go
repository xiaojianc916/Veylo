// Package view renders scheduled automations and their editor. It copies the
// data it draws and calls back into the feature for changes.
package view

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/pattern"
	"poietica/internal/ui/theme"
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
		{"plan", "计划"},
		{"ask", "询问"},
		{"autoedit", "自动编辑"},
		{"auto", "自动"},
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
				comp.Text(c, comp.TextProps{Text: "自动化", Style: t.Text.Heading, Color: t.Color.Fg.Default})
				comp.Text(c, comp.TextProps{
					Text:  "按计划在项目里新建对话并执行提示词；运行由新的 Agent 运行时处理。",
					Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
			})
			if !m.FormOpen {
				if btn := comp.Button(c, comp.ButtonProps{Label: "新建自动化", Icon: icon.Plus, Variant: comp.Primary}); btn.Clicked() && m.OnNew != nil {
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
							Icon: icon.Clock, Title: "还没有自动化",
							Description: "创建一个定时任务，按间隔或每天在项目里执行提示词。",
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
			pattern.Banner(c, pattern.BannerProps{Title: "已保存", Text: m.Message, Tone: comp.RoleSuccess, OnDismiss: m.OnDismiss})
		})
	}
	if m.Error != "" {
		pattern.Banner(c, pattern.BannerProps{Title: "无法继续", Text: m.Error, Tone: comp.RoleDanger, OnDismiss: m.OnDismiss})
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
				comp.Badge(c, comp.BadgeProps{Label: "已启用", Tone: comp.RoleSuccess})
			} else {
				comp.Badge(c, comp.BadgeProps{Label: "已暂停", Tone: comp.RoleNeutral})
			}
			on := job.Enabled
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: "Enable " + job.Title})
			if sw.Changed() && m.OnToggle != nil {
				m.OnToggle(job.ID, on)
			}
		})
		ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
			comp.Text(c, comp.TextProps{
				Text:  "工作区 " + job.Workspace + " · " + modeLabel(job.Mode),
				Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
			}).Grow(1).MaxLines(1)
			comp.Text(c, comp.TextProps{
				Text:  runTimes(job),
				Style: t.Text.Caption, Color: t.Color.Fg.Muted,
			})
		})
		ui.Row(c).Gap(t.Space.Px6).Children(func() {
			run := comp.Button(c, comp.ButtonProps{Label: "立即运行", Icon: icon.Play, Variant: comp.Secondary, Size: comp.SizeSM})
			if run.Clicked() && m.OnRun != nil {
				m.OnRun(job.ID)
			}
			edit := comp.Button(c, comp.ButtonProps{Label: "编辑", Icon: icon.Pencil, Variant: comp.Ghost, Size: comp.SizeSM})
			if edit.Clicked() && m.OnEdit != nil {
				m.OnEdit(job)
			}
			del := comp.Button(c, comp.ButtonProps{Label: "删除", Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM})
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
		title := "新建自动化"
		if m.Form.ID != "" {
			title = "编辑自动化"
		}
		comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		comp.Text(c, comp.TextProps{Text: "标题", Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Input(c, comp.InputProps{Value: &m.Form.Title, Placeholder: "例如：每天检查依赖更新", A11yName: "Title"})
		comp.Text(c, comp.TextProps{Text: "提示词", Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.TextArea(c, comp.TextAreaProps{Value: &m.Form.Prompt, Placeholder: "Agent 每次运行时要做什么", MinHeight: 96, A11yName: "Prompt"})
		comp.Text(c, comp.TextProps{Text: "工作区", Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Input(c, comp.InputProps{Value: &m.Form.Workspace, Placeholder: "/path/to/project", A11yName: "Workspace"})
		comp.Text(c, comp.TextProps{Text: "计划", Style: t.Text.Label, Color: t.Color.Fg.Muted})
		comp.Segmented(c, comp.SegmentedProps{Selected: &m.Form.Schedule, Labels: []string{"按间隔", "每天"}, A11yName: "Schedule"})
		if m.Form.Schedule == 0 {
			comp.Text(c, comp.TextProps{Text: "间隔（分钟，至少 5）", Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			comp.Input(c, comp.InputProps{Value: &m.Form.Interval, Placeholder: "60", A11yName: "Interval"})
		} else {
			comp.Text(c, comp.TextProps{Text: "每天的时间（HH:MM）", Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			comp.Input(c, comp.InputProps{Value: &m.Form.DailyTime, Placeholder: "09:00", A11yName: "Daily time"})
		}
		comp.Text(c, comp.TextProps{Text: "权限模式", Style: t.Text.Label, Color: t.Color.Fg.Muted})
		mode := m.Form.Mode
		comp.Select(c, comp.SelectProps[int]{
			Selected: &mode,
			Options: []comp.Option[int]{
				{Value: 0, Label: "计划"}, {Value: 1, Label: "询问"},
				{Value: 2, Label: "自动编辑"}, {Value: 3, Label: "自动"},
			},
			A11yName: "Mode",
		})
		if mode != m.Form.Mode {
			m.Form.Mode = mode
		}
		ui.Row(c).Gap(t.Space.Px6).Children(func() {
			cancel := comp.Button(c, comp.ButtonProps{Label: "取消", Variant: comp.Ghost})
			if cancel.Clicked() && m.OnCancel != nil {
				m.OnCancel()
			}
			save := comp.Button(c, comp.ButtonProps{Label: "保存", Variant: comp.Primary})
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
			return "每天 09:00"
		}
		return "每天 " + job.DailyTime
	}
	minutes := job.IntervalMinutes
	if minutes < 5 {
		minutes = 60
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("每 %d 小时", minutes/60)
	}
	return fmt.Sprintf("每 %d 分钟", minutes)
}

func modeLabel(mode string) string {
	for _, option := range ModeOptions() {
		if option.Value == mode {
			return option.Label
		}
	}
	if mode == "" {
		return "询问"
	}
	return mode
}

func runTimes(job Job) string {
	parts := []string{}
	if !job.LastRunAt.IsZero() {
		parts = append(parts, "上次 "+job.LastRunAt.Format("01-02 15:04"))
	}
	if job.Enabled && !job.NextRunAt.IsZero() {
		parts = append(parts, "下次 "+job.NextRunAt.Format("01-02 15:04"))
	}
	if job.RunCount > 0 {
		parts = append(parts, fmt.Sprintf("已运行 %d 次", job.RunCount))
	}
	if len(parts) == 0 {
		return "尚未运行"
	}
	return strings.Join(parts, " · ")
}
