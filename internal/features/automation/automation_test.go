package automation_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"poietica/internal/base/db"
	"poietica/internal/contract"
	"poietica/internal/features/automation"
)

type starter struct{ specs []contract.StartSpec }

func (s *starter) StartThread(_ context.Context, spec contract.StartSpec) (contract.ThreadID, error) {
	s.specs = append(s.specs, spec)
	return contract.NewThreadID(), nil
}

func setup(t *testing.T) (*automation.Module, *starter, *time.Time) {
	t.Helper()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(t.TempDir(), "a.db"), Migrations: automation.Migrations(),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)
	clock := &now
	st := &starter{}
	m := automation.New(automation.Deps{
		DB: h.DB, Threads: st, Now: func() time.Time { return *clock },
	})
	if err := m.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = m.Stop(context.Background()) })
	return m, st, clock
}

func baseJob() automation.Job {
	return automation.Job{
		Title: "Daily check", Prompt: "Check the repo", Workspace: "w1",
		Mode: contract.ModeAutoEdit, Schedule: automation.ScheduleInterval, IntervalMinutes: 30,
		Enabled: true,
	}
}

func TestCreateUpdateDelete(t *testing.T) {
	m, _, clock := setup(t)
	ctx := context.Background()
	job, err := m.Create(ctx, baseJob())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if job.ID == "" || !job.NextRunAt.Equal(clock.Add(30*time.Minute)) {
		t.Fatalf("job = %+v", job)
	}
	if job.Mode != contract.ModeAutoEdit {
		t.Fatalf("mode = %q", job.Mode)
	}
	list, err := m.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	job.Title = "Renamed"
	if err := m.Update(ctx, job); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, _ := m.Get(ctx, job.ID)
	if got.Title != "Renamed" {
		t.Fatalf("title = %q", got.Title)
	}
	if err := m.SetEnabled(ctx, job.ID, false); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	got, _ = m.Get(ctx, job.ID)
	if got.Enabled || !got.NextRunAt.IsZero() {
		t.Fatalf("disabled = %+v", got)
	}
	if err := m.Delete(ctx, job.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if list, _ := m.List(ctx); len(list) != 0 {
		t.Fatalf("list after delete = %+v", list)
	}
}

func TestValidation(t *testing.T) {
	m, _, _ := setup(t)
	ctx := context.Background()
	bad := []automation.Job{
		{Title: "", Prompt: "p", Workspace: "w", Schedule: automation.ScheduleInterval, IntervalMinutes: 30},
		{Title: "t", Prompt: "", Workspace: "w", Schedule: automation.ScheduleInterval, IntervalMinutes: 30},
		{Title: "t", Prompt: "p", Workspace: "", Schedule: automation.ScheduleInterval, IntervalMinutes: 30},
		{Title: "t", Prompt: "p", Workspace: "w", Schedule: automation.ScheduleInterval, IntervalMinutes: 1},
		{Title: "t", Prompt: "p", Workspace: "w", Schedule: automation.ScheduleDaily, DailyTime: "25:00"},
		{Title: "t", Prompt: "p", Workspace: "w", Schedule: "weekly"},
		{Title: "t", Prompt: "p", Workspace: "w", Mode: "yolo", Schedule: automation.ScheduleInterval, IntervalMinutes: 30},
	}
	for i, job := range bad {
		if _, err := m.Create(ctx, job); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestRunNowUsesThreadStarter(t *testing.T) {
	m, st, clock := setup(t)
	ctx := context.Background()
	job, _ := m.Create(ctx, baseJob())
	thread, err := m.RunNow(ctx, job.ID)
	if err != nil || thread == "" {
		t.Fatalf("RunNow = %q, %v", thread, err)
	}
	if len(st.specs) != 1 {
		t.Fatalf("specs = %d", len(st.specs))
	}
	spec := st.specs[0]
	if spec.Origin != contract.OriginAutomation || !spec.Headless || spec.Mode != contract.ModeAutoEdit {
		t.Fatalf("spec = %+v", spec)
	}
	if spec.Prompt != "Check the repo" || spec.Title != "Daily check" || spec.Workspace != "w1" {
		t.Fatalf("spec fields = %+v", spec)
	}
	got, _ := m.Get(ctx, job.ID)
	if got.RunCount != 1 || !got.LastRunAt.Equal(*clock) || !got.NextRunAt.Equal(clock.Add(30*time.Minute)) {
		t.Fatalf("job after run = %+v", got)
	}
}

func TestTickRunsDueJobsOnce(t *testing.T) {
	m, st, clock := setup(t)
	ctx := context.Background()
	job, _ := m.Create(ctx, baseJob())
	*clock = clock.Add(29 * time.Minute)
	if err := m.Tick(ctx); err != nil {
		t.Fatalf("Tick early: %v", err)
	}
	if len(st.specs) != 0 {
		t.Fatal("job ran early")
	}
	*clock = clock.Add(2 * time.Minute)
	if err := m.Tick(ctx); err != nil {
		t.Fatalf("Tick due: %v", err)
	}
	if len(st.specs) != 1 {
		t.Fatalf("ran %d times", len(st.specs))
	}
	if err := m.Tick(ctx); err != nil {
		t.Fatalf("Tick again: %v", err)
	}
	if len(st.specs) != 1 {
		t.Fatal("job ran twice")
	}
	_ = job
}

func TestDailySchedule(t *testing.T) {
	m, _, clock := setup(t)
	ctx := context.Background()
	job := baseJob()
	job.Schedule = automation.ScheduleDaily
	job.DailyTime = "09:00"
	created, err := m.Create(ctx, job)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// 10:00 now, so the next 09:00 is tomorrow.
	want := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)
	if !created.NextRunAt.Equal(want) {
		t.Fatalf("next = %v, want %v (now %v)", created.NextRunAt, want, *clock)
	}
}
