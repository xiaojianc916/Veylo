package automation

import (
	"context"
	"strconv"
	"strings"
	"time"

	"poietica/internal/base/db"
	"poietica/internal/contract"
	"poietica/internal/kit/errs"
)

// RunNow starts a job immediately and records the run.
func (m *Module) RunNow(ctx context.Context, id string) (contract.ThreadID, error) {
	job, err := m.Get(ctx, id)
	if err != nil {
		return "", err
	}
	return m.run(ctx, job)
}

// Tick runs every due job once.
func (m *Module) Tick(ctx context.Context) error {
	list, err := m.List(ctx)
	if err != nil {
		return err
	}
	now := m.deps.Now()
	var first error
	for _, job := range list {
		if !job.Enabled || job.NextRunAt.IsZero() || job.NextRunAt.After(now) {
			continue
		}
		if _, err := m.run(ctx, job); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// run starts the thread and updates the job's counters.
func (m *Module) run(ctx context.Context, job Job) (contract.ThreadID, error) {
	if m.deps.Threads == nil {
		return "", errs.Newf(errs.ErrUnsupported, "automation has no thread starter")
	}
	thread, err := m.deps.Threads.StartThread(ctx, contract.StartSpec{
		Workspace: job.Workspace,
		Origin:    contract.OriginAutomation,
		Title:     job.Title,
		Prompt:    job.Prompt,
		Mode:      job.Mode,
		Headless:  true,
	})
	if err != nil {
		return "", err
	}
	now := m.deps.Now()
	job.LastRunAt = now
	job.RunCount++
	job.NextRunAt = nextRun(job, now)
	if err := m.save(ctx, job); err != nil {
		return thread, err
	}
	m.changed()
	return thread, nil
}

func (m *Module) save(ctx context.Context, job Job) error {
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO automation_jobs
		 (id, title, prompt, workspace, mode, schedule, interval_minutes, daily_time,
		  enabled, last_run_at, next_run_at, run_count, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		  title = excluded.title, prompt = excluded.prompt, workspace = excluded.workspace,
		  mode = excluded.mode, schedule = excluded.schedule,
		  interval_minutes = excluded.interval_minutes, daily_time = excluded.daily_time,
		  enabled = excluded.enabled, last_run_at = excluded.last_run_at,
		  next_run_at = excluded.next_run_at, run_count = excluded.run_count`,
		job.ID, job.Title, job.Prompt, string(job.Workspace), string(job.Mode),
		string(job.Schedule), job.IntervalMinutes, job.DailyTime, boolInt(job.Enabled),
		unixOrZero(job.LastRunAt), unixOrZero(job.NextRunAt), job.RunCount, job.CreatedAt.Unix())
	return db.Classify(err)
}

type scanner interface{ Scan(dest ...any) error }

func scanJob(s scanner) (Job, error) {
	var job Job
	var workspace, mode, schedule string
	var enabled int
	var last, next, created int64
	if err := s.Scan(&job.ID, &job.Title, &job.Prompt, &workspace, &mode, &schedule,
		&job.IntervalMinutes, &job.DailyTime, &enabled, &last, &next, &job.RunCount, &created); err != nil {
		return Job{}, err
	}
	job.Workspace = contract.WorkspaceID(workspace)
	job.Mode = contract.Mode(mode)
	job.Schedule = Schedule(schedule)
	job.Enabled = enabled != 0
	job.LastRunAt = fromUnix(last)
	job.NextRunAt = fromUnix(next)
	job.CreatedAt = time.Unix(created, 0)
	return job, nil
}

func validate(job Job) error {
	if strings.TrimSpace(job.Title) == "" {
		return errs.Newf(errs.ErrInvalid, "自动化需要标题")
	}
	if strings.TrimSpace(job.Prompt) == "" {
		return errs.Newf(errs.ErrInvalid, "自动化需要提示词")
	}
	if strings.TrimSpace(string(job.Workspace)) == "" {
		return errs.Newf(errs.ErrInvalid, "自动化需要工作区")
	}
	if job.Schedule != ScheduleDaily && job.Schedule != ScheduleInterval {
		return errs.Newf(errs.ErrInvalid, "未知的计划类型 %q", job.Schedule)
	}
	if job.Schedule == ScheduleInterval && job.IntervalMinutes < 5 {
		return errs.Newf(errs.ErrInvalid, "间隔至少 5 分钟")
	}
	if job.Schedule == ScheduleDaily {
		if _, _, err := parseDaily(job.DailyTime); err != nil {
			return err
		}
	}
	if job.Mode != "" && !job.Mode.Valid() {
		return errs.Newf(errs.ErrInvalid, "未知的权限模式 %q", job.Mode)
	}
	return nil
}

// nextRun computes the next fire time after now.
func nextRun(job Job, now time.Time) time.Time {
	if job.Schedule == ScheduleDaily {
		hour, minute, err := parseDaily(job.DailyTime)
		if err != nil {
			hour, minute = 9, 0
		}
		next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		return next
	}
	minutes := job.IntervalMinutes
	if minutes < 5 {
		minutes = 60
	}
	return now.Add(time.Duration(minutes) * time.Minute)
}

func parseDaily(value string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, 0, errs.Newf(errs.ErrInvalid, "时间格式应为 HH:MM")
	}
	hour, err1 := strconv.Atoi(parts[0])
	minute, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, 0, errs.Newf(errs.ErrInvalid, "时间格式应为 HH:MM")
	}
	return hour, minute, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(v, 0)
}
