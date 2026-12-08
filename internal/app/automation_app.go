package app

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"veylo/internal/contract"
	"veylo/internal/features/automation"
	automationview "veylo/internal/features/automation/view"
	"veylo/internal/locales"
	"veylo/internal/ui/theme"
)

// autoError maps a validation code onto the user's language. Other errors keep
// their own text; only the module's refusals need a translation.
func (a *App) autoError(err error) string {
	var v *automation.ValidationError
	if !errors.As(err, &v) {
		return err.Error()
	}
	switch v.Code {
	case automation.ErrTitle:
		return locales.AutoErrTitle()
	case automation.ErrPrompt:
		return locales.AutoErrPrompt()
	case automation.ErrWorkspace:
		return locales.AutoErrWorkspace()
	case automation.ErrSchedule:
		return locales.AutoErrSchedule(v.Arg)
	case automation.ErrInterval:
		return locales.AutoErrInterval()
	case automation.ErrMode:
		return locales.AutoErrMode(v.Arg)
	case automation.ErrTime:
		return locales.AutoErrTime()
	}
	return err.Error()
}

func (a *App) ensureAutomationsLoaded() {
	if a.auto.Loaded || a.auto.Loading || a.autom == nil {
		return
	}
	a.reloadAutomations()
}

func (a *App) reloadAutomations() {
	if a.autom == nil || a.auto.Loading {
		return
	}
	a.auto.Loading = true
	go func() {
		jobs, err := a.autom.List(context.Background())
		a.uiPost(func() {
			a.auto.Loading = false
			a.auto.Loaded = true
			if err != nil {
				a.auto.View.Error.Set(a.autoError(err))
				a.invalidate()
				return
			}
			a.auto.View.Jobs.Set(convertJobs(jobs))
			a.invalidate()
		})
	}()
}

func convertJobs(jobs []automation.Job) []automationview.Job {
	out := make([]automationview.Job, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, automationview.Job{
			ID: j.ID, Title: j.Title, Prompt: j.Prompt, Workspace: string(j.Workspace),
			Schedule: string(j.Schedule), IntervalMinutes: j.IntervalMinutes,
			DailyTime: j.DailyTime, Mode: string(j.Mode), Enabled: j.Enabled,
			LastRunAt: j.LastRunAt, NextRunAt: j.NextRunAt, RunCount: j.RunCount,
		})
	}
	return out
}

// automationsNewPage draws the automations page. It only draws: the model is
// prepared by prepareAutomationsPage in tick.
func (a *App) automationsNewPage() {
	if a.autom == nil {
		return
	}
	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs())
		theme.PushScope(res)
		defer theme.PopScope()
	}
	a.auto.View.Page()
}

// prepareAutomationsPage fills the page's model before the frame draws it.
func (a *App) prepareAutomationsPage() {
	if a.autom == nil {
		return
	}
	a.ensureAutomationsLoaded()
	m := &a.auto.View
	m.OnNew = a.openAutomationForm
	m.OnEdit = a.editAutomationForm
	m.OnToggle = a.toggleAutomation
	m.OnRun = a.runAutomationNow
	m.OnDelete = a.deleteAutomationJob
	m.OnSave = a.saveAutomation
	m.OnCancel = func() { m.FormOpen.Set(false) }
	m.OnDismiss = func() { m.Message.Set(""); m.Error.Set("") }
}

func (a *App) openAutomationForm() {
	a.auto.View.FormOpen.Set(true)
	a.auto.View.Form.SetValues(automationview.FormValues{
		Workspace: a.defaultWorkspace(),
		Schedule:  0,
		Interval:  "60",
		DailyTime: "09:00",
		Mode:      2, // autoedit
	})
	a.auto.View.Message.Set("")
	a.auto.View.Error.Set("")
}

func (a *App) editAutomationForm(job automationview.Job) {
	mode := 2
	for i, option := range automationview.ModeOptions() {
		if option.Value == job.Mode {
			mode = i
		}
	}
	schedule := 0
	if job.Schedule == string(automation.ScheduleDaily) {
		schedule = 1
	}
	a.auto.View.FormOpen.Set(true)
	a.auto.View.Form.SetValues(automationview.FormValues{
		ID: job.ID, Title: job.Title, Prompt: job.Prompt, Workspace: job.Workspace,
		Schedule: schedule, Interval: strconv.Itoa(job.IntervalMinutes),
		DailyTime: job.DailyTime, Mode: mode,
	})
}

func (a *App) toggleAutomation(id string, enabled bool) {
	go func() {
		err := a.autom.SetEnabled(context.Background(), id, enabled)
		a.uiPost(func() {
			if err != nil {
				a.auto.View.Error.Set(a.autoError(err))
			}
			a.reloadAutomations()
			a.invalidate()
		})
	}()
}

func (a *App) runAutomationNow(id string) {
	go func() {
		thread, err := a.autom.RunNow(context.Background(), id)
		a.uiPost(func() {
			if err != nil {
				a.auto.View.Error.Set(a.autoError(err))
			} else {
				a.auto.View.Message.Set(locales.WbJobStarted(string(thread)))
				a.reloadConvThreads()
			}
			a.reloadAutomations()
			a.invalidate()
		})
	}()
}

func (a *App) deleteAutomationJob(id string) {
	go func() {
		err := a.autom.Delete(context.Background(), id)
		a.uiPost(func() {
			if err != nil {
				a.auto.View.Error.Set(a.autoError(err))
			}
			a.reloadAutomations()
			a.invalidate()
		})
	}()
}

func (a *App) saveAutomation(form automationview.FormValues) {
	job := automation.Job{
		ID:        form.ID,
		Title:     strings.TrimSpace(form.Title),
		Prompt:    strings.TrimSpace(form.Prompt),
		Workspace: contract.WorkspaceID(strings.TrimSpace(form.Workspace)),
		Mode:      automationMode(form.Mode),
		Enabled:   true,
		Schedule:  automation.ScheduleInterval,
	}
	if form.Schedule == 1 {
		job.Schedule = automation.ScheduleDaily
		job.DailyTime = strings.TrimSpace(form.DailyTime)
	} else {
		minutes, _ := strconv.Atoi(strings.TrimSpace(form.Interval))
		job.IntervalMinutes = minutes
	}
	go func() {
		var err error
		if job.ID == "" {
			_, err = a.autom.Create(context.Background(), job)
		} else {
			err = a.autom.Update(context.Background(), job)
		}
		a.uiPost(func() {
			if err != nil {
				a.auto.View.Error.Set(a.autoError(err))
				a.invalidate()
				return
			}
			a.auto.View.FormOpen.Set(false)
			a.auto.View.Message.Set(locales.WbJobSaved(job.Title))
			a.auto.View.Error.Set("")
			a.reloadAutomations()
			a.invalidate()
		})
	}()
}

func automationMode(index int) contract.Mode {
	options := automationview.ModeOptions()
	if index < 0 || index >= len(options) {
		return contract.ModeAutoEdit
	}
	return contract.Mode(options[index].Value)
}
