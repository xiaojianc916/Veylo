// Package automation owns scheduled jobs. A job starts a new thread through
// contract.ThreadStarter with the automation origin and headless approvals, so
// the conversation feature keeps ownership of threads and the agent.
package automation

import (
	"context"
	"embed"
	"strings"
	"sync"
	"time"

	"poietica/internal/base/db"
	"poietica/internal/contract"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migrations returns this module's tables.
func Migrations() []db.Migration {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		panic(err)
	}
	var out []db.Migration
	for _, e := range entries {
		data, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			panic(err)
		}
		out = append(out, db.Migration{
			Module: "automation", Version: len(out) + 1, Name: e.Name(), SQL: string(data),
		})
	}
	return out
}

// Schedule is how a job repeats.
type Schedule string

const (
	ScheduleInterval Schedule = "interval"
	ScheduleDaily    Schedule = "daily"
)

// Job is one scheduled automation.
type Job struct {
	ID              string
	Title           string
	Prompt          string
	Workspace       contract.WorkspaceID
	Mode            contract.Mode
	Schedule        Schedule
	IntervalMinutes int
	DailyTime       string
	Enabled         bool
	LastRunAt       time.Time
	NextRunAt       time.Time
	RunCount        int
	CreatedAt       time.Time
}

// Deps are the module's collaborators.
type Deps struct {
	DB *db.DB
	// Threads starts the thread a job runs in. features/conversation
	// implements it.
	Threads contract.ThreadStarter
	// AutoRun starts the 30-second scheduler. Tests leave it false and call
	// Tick.
	AutoRun bool
	// OnChanged runs after a job is created, updated or run.
	OnChanged func()
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
}

// Module owns scheduled jobs.
type Module struct {
	deps Deps

	mu     sync.Mutex
	cancel context.CancelFunc
}

// New returns the module.
func New(deps Deps) *Module {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Module{deps: deps}
}

// Name implements the module contract.
func (m *Module) Name() string { return "automation" }

// Migrations implements the module contract.
func (m *Module) Migrations() []db.Migration { return Migrations() }

// Start schedules due jobs when AutoRun is set.
func (m *Module) Start(ctx context.Context) error {
	if err := m.normalizeNextRuns(ctx); err != nil {
		return err
	}
	if !m.deps.AutoRun {
		return nil
	}
	loopCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.cancel = cancel
	m.mu.Unlock()
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		_ = m.Tick(loopCtx)
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				_ = m.Tick(loopCtx)
			}
		}
	}()
	return nil
}

// Stop cancels the scheduler.
func (m *Module) Stop(context.Context) error {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// normalizeNextRuns gives enabled jobs a next time so they do not all fire at
// startup after an upgrade.
func (m *Module) normalizeNextRuns(ctx context.Context) error {
	list, err := m.List(ctx)
	if err != nil {
		return err
	}
	now := m.deps.Now()
	for _, job := range list {
		if !job.Enabled || !job.NextRunAt.IsZero() {
			continue
		}
		job.NextRunAt = nextRun(job, now)
		if err := m.save(ctx, job); err != nil {
			return err
		}
	}
	return nil
}

// List returns jobs, soonest next run first.
func (m *Module) List(ctx context.Context) ([]Job, error) {
	rows, err := m.deps.DB.Read().QueryContext(ctx,
		`SELECT id, title, prompt, workspace, mode, schedule, interval_minutes, daily_time,
		        enabled, last_run_at, next_run_at, run_count, created_at
		 FROM automation_jobs ORDER BY enabled DESC, next_run_at ASC, created_at ASC`)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, db.Classify(err)
		}
		out = append(out, job)
	}
	return out, db.Classify(rows.Err())
}

// Get returns one job.
func (m *Module) Get(ctx context.Context, id string) (Job, error) {
	row := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT id, title, prompt, workspace, mode, schedule, interval_minutes, daily_time,
		        enabled, last_run_at, next_run_at, run_count, created_at
		 FROM automation_jobs WHERE id = ?`, id)
	job, err := scanJob(row)
	if err != nil {
		return Job{}, db.Classify(err)
	}
	return job, nil
}

// Create validates and stores a job, computing its first run.
func (m *Module) Create(ctx context.Context, job Job) (Job, error) {
	if err := validate(job); err != nil {
		return Job{}, err
	}
	if job.ID == "" {
		job.ID = string(contract.NewThreadID())
	}
	job.CreatedAt = m.deps.Now()
	job.NextRunAt = nextRun(job, m.deps.Now())
	if err := m.save(ctx, job); err != nil {
		return Job{}, err
	}
	m.changed()
	return job, nil
}

// Update rewrites a job, keeping its run counters.
func (m *Module) Update(ctx context.Context, job Job) error {
	existing, err := m.Get(ctx, job.ID)
	if err != nil {
		return err
	}
	job.LastRunAt, job.RunCount, job.CreatedAt = existing.LastRunAt, existing.RunCount, existing.CreatedAt
	if err := validate(job); err != nil {
		return err
	}
	if job.Enabled {
		job.NextRunAt = nextRun(job, m.deps.Now())
	}
	if err := m.save(ctx, job); err != nil {
		return err
	}
	m.changed()
	return nil
}

// Delete removes a job.
func (m *Module) Delete(ctx context.Context, id string) error {
	if _, err := m.deps.DB.Write().ExecContext(ctx, `DELETE FROM automation_jobs WHERE id = ?`, id); err != nil {
		return db.Classify(err)
	}
	m.changed()
	return nil
}

// SetEnabled toggles a job and recomputes its next run.
func (m *Module) SetEnabled(ctx context.Context, id string, enabled bool) error {
	job, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	job.Enabled = enabled
	if enabled {
		job.NextRunAt = nextRun(job, m.deps.Now())
	} else {
		job.NextRunAt = time.Time{}
	}
	if err := m.save(ctx, job); err != nil {
		return err
	}
	m.changed()
	return nil
}

func (m *Module) changed() {
	if m.deps.OnChanged != nil {
		m.deps.OnChanged()
	}
}

// scheduleLabel renders the schedule for the UI.
func scheduleLabel(job Job) string {
	if job.Schedule == ScheduleDaily {
		if strings.TrimSpace(job.DailyTime) == "" {
			return "每天 09:00"
		}
		return "每天 " + job.DailyTime
	}
	minutes := job.IntervalMinutes
	if minutes < 5 {
		minutes = 60
	}
	if minutes%60 == 0 {
		return "每 " + itoa(minutes/60) + " 小时"
	}
	return "每 " + itoa(minutes) + " 分钟"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
