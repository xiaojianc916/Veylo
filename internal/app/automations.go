package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"poietica/internal/domain"
)

const automationTick = 30 * time.Second

func (a *App) automationLoop(ctx context.Context) {
	ticker := time.NewTicker(automationTick)
	defer ticker.Stop()
	a.dispatchDueAutomations()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.dispatchDueAutomations()
		}
	}
}

// ReloadAutomations refreshes the list shown on the Automations page.
func (a *App) ReloadAutomations() {
	list, err := a.store.ListAutomations()
	if err != nil {
		a.automationError = err.Error()
		return
	}
	a.automations = list
	a.automationLoaded = true
}

func (a *App) ensureAutomations() {
	if !a.automationLoaded {
		a.ReloadAutomations()
	}
}

func (a *App) dispatchDueAutomations() {
	a.automationMu.Lock()
	defer a.automationMu.Unlock()
	list, err := a.store.ListAutomations()
	if err != nil {
		a.automationError = err.Error()
		return
	}
	now := time.Now()
	for _, au := range list {
		if !au.Enabled || strings.TrimSpace(au.Workspace) == "" {
			continue
		}
		if au.NextRunAt.IsZero() {
			au.NextRunAt = nextRunTime(au, now)
			_ = a.store.UpdateAutomation(au)
			continue
		}
		if au.NextRunAt.After(now) {
			continue
		}
		a.dispatchAutomationLocked(au, now)
	}
}

// RunAutomation starts an automation now.
func (a *App) RunAutomation(id string) {
	a.automationMu.Lock()
	defer a.automationMu.Unlock()
	au, err := a.store.GetAutomation(id)
	if err != nil {
		a.automationError = err.Error()
		return
	}
	a.dispatchAutomationLocked(au, time.Now())
}

func (a *App) dispatchAutomationLocked(au domain.Automation, now time.Time) {
	profileID := au.ProfileID
	if profileID == "" || func() bool { _, err := a.store.GetProfile(profileID); return err != nil }() {
		profileID = a.activeProfile.ID
	}
	thread, err := a.store.CreateThread(domain.Thread{
		Title:        au.Title,
		Workspace:    au.Workspace,
		ProfileID:    profileID,
		ApprovalMode: au.ApprovalMode,
		Mode:         au.Mode,
	})
	if err != nil {
		a.automationError = err.Error()
		return
	}
	if _, _, err := a.engine.Send(thread.ID, au.Prompt); err != nil {
		a.automationError = err.Error()
		return
	}
	next := nextRunTime(au, now)
	if err := a.store.MarkAutomationRun(au.ID, now, next); err != nil {
		a.automationError = err.Error()
	}
	a.automationMessage = fmt.Sprintf("%s 已在“%s”中启动。", au.Title, thread.Title)
	a.dispatch(func() {
		a.ReloadAutomations()
		a.ReloadThreads()
		a.invalidate()
	})
	if a.win != nil && mygo.NotificationsSupported() {
		_ = mygo.NewNotification(mygo.NotificationOptions{
			Title: "自动化已启动",
			Body:  au.Title,
		}).Show()
	}
}

func nextRunTime(au domain.Automation, now time.Time) time.Time {
	if au.Schedule == domain.ScheduleDaily {
		hour, minute := 9, 0
		if parts := strings.Split(au.DailyTime, ":"); len(parts) == 2 {
			if h, err := strconv.Atoi(parts[0]); err == nil {
				hour = h
			}
			if m, err := strconv.Atoi(parts[1]); err == nil {
				minute = m
			}
		}
		if hour < 0 || hour > 23 {
			hour = 9
		}
		if minute < 0 || minute > 59 {
			minute = 0
		}
		next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		return next
	}
	minutes := au.IntervalMinutes
	if minutes < 5 {
		minutes = 60
	}
	return now.Add(time.Duration(minutes) * time.Minute)
}

// --- form -------------------------------------------------------------------

func (a *App) newAutomationForm() {
	a.automationFormOpen = true
	a.automationEditing = ""
	a.automationTitle = ""
	a.automationPrompt = ""
	a.automationWorkspace = a.defaultWorkspace()
	a.automationSchedule = 0
	a.automationInterval = 60
	a.automationDaily = "09:00"
	a.automationApproval = a.homeApproval
	a.automationError = ""
}

func (a *App) editAutomation(au domain.Automation) {
	a.automationFormOpen = true
	a.automationEditing = au.ID
	a.automationTitle = au.Title
	a.automationPrompt = au.Prompt
	a.automationWorkspace = au.Workspace
	if au.Schedule == domain.ScheduleDaily {
		a.automationSchedule = 1
	} else {
		a.automationSchedule = 0
	}
	a.automationInterval = float64(au.IntervalMinutes)
	a.automationDaily = au.DailyTime
	a.automationApproval = au.ApprovalMode
	a.automationError = ""
}

func (a *App) saveAutomationForm() {
	title := strings.TrimSpace(a.automationTitle)
	prompt := strings.TrimSpace(a.automationPrompt)
	workspace := strings.TrimSpace(a.automationWorkspace)
	switch {
	case title == "":
		a.automationError = "Give the automation a title."
		return
	case prompt == "":
		a.automationError = "The prompt is empty."
		return
	case workspace == "":
		a.automationError = "Choose a workspace."
		return
	}
	now := time.Now()
	au := domain.Automation{
		ID:              a.automationEditing,
		Title:           title,
		Prompt:          prompt,
		Workspace:       workspace,
		ProfileID:       a.activeProfile.ID,
		ApprovalMode:    a.automationApproval,
		Mode:            domain.ModeChat,
		Enabled:         true,
		Schedule:        domain.ScheduleInterval,
		IntervalMinutes: int(a.automationInterval),
		DailyTime:       a.automationDaily,
	}
	if a.automationSchedule == 1 {
		au.Schedule = domain.ScheduleDaily
	}
	if au.ID == "" {
		au.NextRunAt = nextRunTime(au, now)
		created, err := a.store.CreateAutomation(au)
		if err != nil {
			a.automationError = err.Error()
			return
		}
		au = created
	} else {
		existing, err := a.store.GetAutomation(au.ID)
		if err != nil {
			a.automationError = err.Error()
			return
		}
		existing.Title = au.Title
		existing.Prompt = au.Prompt
		existing.Workspace = au.Workspace
		existing.ProfileID = au.ProfileID
		existing.ApprovalMode = au.ApprovalMode
		existing.Schedule = au.Schedule
		existing.IntervalMinutes = au.IntervalMinutes
		existing.DailyTime = au.DailyTime
		if existing.Enabled {
			existing.NextRunAt = nextRunTime(existing, now)
		}
		if err := a.store.UpdateAutomation(existing); err != nil {
			a.automationError = err.Error()
			return
		}
		au = existing
	}
	a.automationFormOpen = false
	a.automationEditing = ""
	a.ReloadAutomations()
	a.automationMessage = "已保存“" + au.Title + "”。"
}

func (a *App) setAutomationEnabled(au domain.Automation, enabled bool) {
	au.Enabled = enabled
	if enabled {
		au.NextRunAt = nextRunTime(au, time.Now())
	}
	if err := a.store.UpdateAutomation(au); err != nil {
		a.automationError = err.Error()
		return
	}
	a.ReloadAutomations()
}

func (a *App) deleteAutomation(id string) {
	if err := a.store.DeleteAutomation(id); err != nil {
		a.automationError = err.Error()
		return
	}
	a.ReloadAutomations()
}

// --- page -------------------------------------------------------------------

func (a *App) automationsPage(c *ui.Context) {
	p := a.style(c)
	a.ensureAutomations()
	ui.Column(c).Fill().Background(p.Ground).Children(func() {
		ui.Row(c).Padding(20, 24, 8, 24).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, "自动化").FontSize(22).Bold().TextColor(p.Text)
				ui.Text(c, "按计划在项目里新建对话并执行提示词").
					FontSize(13).TextColor(p.TextMuted)
			})
			if !a.automationFormOpen {
				pButton(c, "新建自动化", "plus", buttonPrimary, a.newAutomationForm)
			}
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).MaxWidth(860).Padding(0, 24, 24, 24).Gap(12).Children(func() {
				if a.automationMessage != "" {
					ui.Row(c).Background(p.Card).Radius(10).Padding(10, 12).Gap(8).
						BorderWidth(0, 0, 0, 3).BorderColor(p.Success).Children(func() {
						ui.Icon(c, icon("check")).FontSize(14).TextColor(p.Success)
						ui.Text(c, a.automationMessage).FontSize(12).TextColor(p.Text).Grow(1)
						a.pIconButton(c, "x", "Dismiss", 24, false, func() { a.automationMessage = "" })
					})
				}
				if a.automationError != "" {
					ui.Row(c).Background(p.Card).Radius(10).Padding(10, 12).Gap(8).
						BorderWidth(0, 0, 0, 3).BorderColor(p.Danger).Children(func() {
						ui.Icon(c, icon("warning")).FontSize(14).TextColor(p.Danger)
						ui.Text(c, a.automationError).FontSize(12).TextColor(p.Danger).Grow(1)
						a.pIconButton(c, "x", "Dismiss", 24, false, func() { a.automationError = "" })
					})
				}
				if a.automationFormOpen {
					a.automationForm(c)
				}
				if len(a.automations) == 0 && !a.automationFormOpen {
					a.pCard(c, 16, func() {
						ui.Text(c, "还没有自动化").FontSize(14).Bold().TextColor(p.Text)
						ui.Text(c, "创建一条，让它在计划时间新建对话并运行。").
							FontSize(12).TextColor(p.TextMuted)
					})
				}
				for _, au := range a.automations {
					a.automationCard(c, au)
				}
			})
		})
	})
}

func (a *App) automationForm(c *ui.Context) {
	p := a.style(c)
	title := "新建自动化"
	if a.automationEditing != "" {
		title = "编辑自动化"
	}
	a.pCard(c, 16, func() {
		ui.Text(c, title).FontSize(14).Bold().TextColor(p.Text)
		ui.Row(c).Gap(12).Wrap().Children(func() {
			ui.Column(c).Gap(4).Width(320).Children(func() {
				ui.Text(c, "标题").FontSize(11).Bold().TextColor(p.TextMuted)
				a.pInput(c, &a.automationTitle, "夜间依赖检查", "自动化标题")
			})
			ui.Column(c).Gap(4).Width(220).Children(func() {
				ui.Text(c, "批准方式").FontSize(11).Bold().TextColor(p.TextMuted)
				a.approvalMenuChip(c, &a.automationApproval, nil)
			})
		})
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, "提示词").FontSize(11).Bold().TextColor(p.TextMuted)
			a.pTextArea(c, &a.automationPrompt, 4, 12,
				"每次运行时要 agent 做什么？", "自动化提示词")
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ws := a.automationWorkspace
			label := "选择工作区"
			if ws != "" {
				label = baseName(ws)
			}
			a.pChipButton(c, label, "folder", false, func() {
				if a.win == nil {
					return
				}
				dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent: a.win, Title: "Automation workspace", Directory: true, ButtonLabel: "Use folder",
				})
				if err == nil && len(dirs) > 0 {
					a.automationWorkspace = dirs[0]
				}
			})
			kind := "按间隔"
			if a.automationSchedule == 1 {
				kind = "每天"
			}
			a.pMenuChip(c, kind, func(m *ui.Menu) {
				if m.Item("按间隔").Radio(a.automationSchedule == 0).Chosen() {
					a.automationSchedule = 0
				}
				if m.Item("每天").Radio(a.automationSchedule == 1).Chosen() {
					a.automationSchedule = 1
				}
			})
			if a.automationSchedule == 0 {
				ui.NumberInput(c, &a.automationInterval, 5, 10080, 5).Width(120).Height(32).
					Radius(8).Background(p.Input).Border(1, p.InputBorder)
				ui.Text(c, "分钟").FontSize(12).TextColor(p.TextMuted)
			} else {
				a.pInput(c, &a.automationDaily, "09:00", "Time of day")
				ui.Text(c, "本地时间").FontSize(12).TextColor(p.TextMuted)
			}
		})
		if a.automationError != "" {
			ui.Text(c, a.automationError).FontSize(12).TextColor(p.Danger)
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.Spacer(c)
			pButton(c, "取消", "", buttonGhost, func() {
				a.automationFormOpen = false
				a.automationEditing = ""
			})
			pButton(c, "保存自动化", "", buttonPrimary, a.saveAutomationForm)
		})
	})
}

func (a *App) automationCard(c *ui.Context, au domain.Automation) {
	p := a.style(c)
	a.pCard(c, 14, func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon("clock")).FontSize(16).TextColor(p.TextMuted)
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, au.Title).FontSize(14).Bold().TextColor(p.Text)
					pBadge(c, au.ScheduleDescription(), p.TextMuted)
					if !au.Enabled {
						pBadge(c, "已暂停", p.Warning)
					}
				})
				ui.Text(c, au.Prompt).FontSize(12).TextColor(p.TextMuted).MaxLines(2)
				ui.Text(c, shortPath(au.Workspace)).FontSize(11).TextColor(p.TextSubtle).SingleLine()
			})
			enabled := au.Enabled
			sw := ui.Switch(c, &enabled).Label("Enabled")
			if sw.Changed() {
				a.setAutomationEnabled(au, enabled)
			}
			pButton(c, "立即运行", "play", buttonSecondary, func() {
				a.RunAutomation(au.ID)
			})
			pButton(c, "编辑", "", buttonGhost, func() {
				a.editAutomation(au)
			})
			a.pIconButton(c, "trash", "Delete automation", 28, false, func() {
				a.deleteAutomation(au.ID)
			})
		})
		ui.Row(c).Gap(12).Children(func() {
			last := "从未"
			if !au.LastRunAt.IsZero() {
				last = relativeTime(au.LastRunAt)
			}
			next := "未安排"
			if !au.NextRunAt.IsZero() {
				next = au.NextRunAt.Format("Jan 2 15:04")
			}
			ui.Text(c, "上次运行 "+last).FontSize(10).TextColor(p.TextSubtle)
			ui.Text(c, "下次运行 "+next).FontSize(10).TextColor(p.TextSubtle)
			ui.Text(c, fmt.Sprintf("%d 次运行", au.RunCount)).FontSize(10).TextColor(p.TextSubtle)
		})
	})
}
