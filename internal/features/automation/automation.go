package automation

import (
	"context"
	"embed"
	"sync"
	"time"

	"veylo/internal/base/db"
	"veylo/internal/contract"
	"veylo/internal/workbench"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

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

type Schedule string

const (
	ScheduleInterval Schedule = "interval"
	ScheduleDaily    Schedule = "daily"
)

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

type Deps struct {
	DB        *db.DB
	Threads   contract.ThreadStarter
	AutoRun   bool
	OnChanged func()
	Now       func() time.Time
}

type Module struct {
	deps Deps

	mu     sync.Mutex
	cancel context.CancelFunc
}

func New(deps Deps) *Module {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Module{deps: deps}
}

func (m *Module) Name() string { return "automation" }

func (m *Module) Migrations() []db.Migration { return Migrations() }

func (m *Module) Contribute(*workbench.Registry) {}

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

func (m *Module) Delete(ctx context.Context, id string) error {
	if _, err := m.deps.DB.Write().ExecContext(ctx, `DELETE FROM automation_jobs WHERE id = ?`, id); err != nil {
		return db.Classify(err)
	}
	m.changed()
	return nil
}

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
