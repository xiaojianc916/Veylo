package app

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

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

// ensureAutomations loads the job list once.
func (a *App) ensureAutomationsLoaded() {
	if a.autoLoaded || a.autoLoading || a.autom == nil {
		return
	}
	a.reloadAutomations()
}

// reloadAutomations refreshes the list from the module.
func (a *App) reloadAutomations() {
	if a.autom == nil || a.autoLoading {
		return
	}
	a.autoLoading = true
	go func() {
		jobs, err := a.autom.List(context.Background())
		a.uiPost(func() {
			a.autoLoading = false
			a.autoLoaded = true
			if err != nil {
				a.autoView.Error = a.autoError(err)
				a.invalidate()
				return
			}
			a.autoView.Jobs = convertJobs(jobs)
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

// automationsNewPage renders the new automations surface.
func (a *App) automationsNewPage(c *ui.Context) {
	if a.autom == nil {
		return
	}
	a.ensureAutomationsLoaded()
	m := &a.autoView
	m.OnNew = a.openAutomationForm
	m.OnEdit = a.editAutomationForm
	m.OnToggle = a.toggleAutomation
	m.OnRun = a.runAutomationNow
	m.OnDelete = a.deleteAutomationJob
	m.OnSave = a.saveAutomation
	m.OnCancel = func() { m.FormOpen = false }
	m.OnDismiss = func() { m.Message = ""; m.Error = "" }
	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs(c))
		theme.PushScope(res)
		defer theme.PopScope()
	}
	m.Page(c)
}

func (a *App) openAutomationForm() {
	a.autoView.FormOpen = true
	a.autoView.Form = automationview.Form{
		Workspace: a.defaultWorkspace(),
		Schedule:  0,
		Interval:  "60",
		DailyTime: "09:00",
		Mode:      2, // autoedit
	}
	a.autoView.Message = ""
	a.autoView.Error = ""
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
	a.autoView.FormOpen = true
	a.autoView.Form = automationview.Form{
		ID: job.ID, Title: job.Title, Prompt: job.Prompt, Workspace: job.Workspace,
		Schedule: schedule, Interval: strconv.Itoa(job.IntervalMinutes),
		DailyTime: job.DailyTime, Mode: mode,
	}
}

func (a *App) toggleAutomation(id string, enabled bool) {
	go func() {
		err := a.autom.SetEnabled(context.Background(), id, enabled)
		a.uiPost(func() {
			if err != nil {
				a.autoView.Error = a.autoError(err)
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
				a.autoView.Error = a.autoError(err)
			} else {
				a.autoView.Message = locales.WbJobStarted(string(thread))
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
				a.autoView.Error = a.autoError(err)
			}
			a.reloadAutomations()
			a.invalidate()
		})
	}()
}

func (a *App) saveAutomation(form automationview.Form) {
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
				a.autoView.Error = a.autoError(err)
				a.invalidate()
				return
			}
			a.autoView.FormOpen = false
			a.autoView.Message = locales.WbJobSaved(job.Title)
			a.autoView.Error = ""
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
