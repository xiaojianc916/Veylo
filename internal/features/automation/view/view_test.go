package view_test

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	
	"veylo/internal/ui/uitest"

	"veylo/internal/features/automation/view"
)

func sampleJob() view.Job {
	return view.Job{
		ID: "a1", Title: "Daily check", Prompt: "Check", Workspace: "/w",
		Schedule: "interval", IntervalMinutes: 30, Mode: "autoedit", Enabled: true,
		LastRunAt: time.Date(2026, 12, 6, 9, 0, 0, 0, time.Local),
		NextRunAt: time.Date(2026, 12, 6, 9, 30, 0, 0, time.Local),
		RunCount:  2,
	}
}

// TestMain pins the shipping language so the copy assertions stay meaningful.
func TestMain(m *testing.M) {
	_ = os.Setenv("MYGO_LOCALE", "zh-Hans")
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

func TestListAndEmpty(t *testing.T) {
	m := view.NewModel()
	tt := uitest.New(t, m.Page, 900, 700)
	if !tt.HasText("还没有自动化") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.Jobs.Set([]view.Job{sampleJob()})
	tt.Frame()
	for _, want := range []string{"Daily check", "每 30 分钟", "已启用", "已运行 2 次", "立即运行", "编辑", "删除"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestRunAndEdit(t *testing.T) {
	ran, edited := "", ""
	m := view.NewModel()
	m.Jobs.Set([]view.Job{sampleJob()})
	m.OnRun = func(id string) { ran = id }
	m.OnEdit = func(job view.Job) { edited = job.ID }
	tt := uitest.New(t, m.Page, 900, 700)
	if err := tt.Click("立即运行"); err != nil {
		t.Fatalf("Click run: %v", err)
	}
	tt.Frame()
	if ran != "a1" {
		t.Fatalf("ran = %q", ran)
	}
	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("Click edit: %v", err)
	}
	tt.Frame()
	if edited != "a1" {
		t.Fatalf("edited = %q", edited)
	}
}

func TestFormSaves(t *testing.T) {
	m := view.NewModel()
	m.FormOpen.Set(true)
	m.Form.SetValues(view.FormValues{
		Title: "Nightly", Prompt: "Do it", Workspace: "/w",
		Schedule: 0, Interval: "60", Mode: 2,
	})
	var saved view.FormValues
	m.OnSave = func(form view.FormValues) { saved = form }
	tt := uitest.New(t, m.Page, 900, 800)
	for _, want := range []string{"新建自动化", "标题", "提示词", "按间隔", "间隔（分钟，至少 5）"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("Click save: %v", err)
	}
	tt.Frame()
	if saved.Title != "Nightly" || saved.Interval != "60" || saved.Mode != 2 {
		t.Fatalf("saved = %+v", saved)
	}
}

func TestDailyForm(t *testing.T) {
	m := view.NewModel()
	m.FormOpen.Set(true)
	m.Form.SetValues(view.FormValues{Schedule: 1, DailyTime: "08:30"})
	tt := uitest.New(t, m.Page, 900, 800)
	if !tt.HasText("每天的时间（HH:MM）") || !tt.HasText("Daily time") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestFormFollowsScheduleSwitch changes the schedule while the form is mounted
// and expects the field below it to follow without remounting the page.
func TestFormFollowsScheduleSwitch(t *testing.T) {
	m := view.NewModel()
	m.FormOpen.Set(true)
	m.Form.SetValues(view.FormValues{Schedule: 0, Interval: "30"})
	tt := uitest.New(t, m.Page, 900, 800)
	if !tt.HasText("间隔（分钟，至少 5）") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.Form.Schedule.Set(1)
	tt.Frame()
	if tt.HasText("间隔（分钟，至少 5）") {
		t.Fatalf("interval help still shows: %q", tt.Texts())
	}
	if !tt.HasText("每天的时间（HH:MM）") {
		t.Fatalf("daily help missing: %q", tt.Texts())
	}
}

// TestBannersFollowMessage sets and clears the banner text after mount.
func TestBannersFollowMessage(t *testing.T) {
	m := view.NewModel()
	tt := uitest.New(t, m.Page, 900, 700)
	m.Message.Set("saved one")
	tt.Frame()
	if !tt.HasText("saved one") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.Message.Set("saved two")
	tt.Frame()
	if !tt.HasText("saved two") || tt.HasText("saved one") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.Message.Set("")
	tt.Frame()
	if tt.HasText("saved two") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}
