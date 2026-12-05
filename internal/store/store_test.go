package store

import (
	"path/filepath"
	"testing"
	"time"

	"poietica/internal/domain"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestThreadsMessagesAndSearch(t *testing.T) {
	st := testStore(t)
	th, err := st.CreateThread(domain.Thread{Title: "First", Workspace: `C:\work`, Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if th.ApprovalMode != domain.ApprovalBuild {
		t.Fatalf("default approval = %q", th.ApprovalMode)
	}
	user, err := st.AppendMessage(domain.Message{
		ThreadID: th.ID,
		Role:     domain.RoleUser,
		Parts:    []domain.Part{domain.TextPart("Explain the cache")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if user.Seq != 1 {
		t.Fatalf("first seq = %d", user.Seq)
	}
	_, err = st.AppendMessage(domain.Message{
		ThreadID: th.ID,
		Role:     domain.RoleAssistant,
		Parts:    []domain.Part{domain.TextPart("It stores values.")},
	})
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := st.ListMessages(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Text() != "Explain the cache" {
		t.Fatalf("messages = %+v", msgs)
	}
	got, err := st.GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.MessageCount != 2 || got.Preview == "" || got.Effort != "high" {
		t.Fatalf("thread summary = %+v", got)
	}

	list, err := st.ListThreads(domain.ThreadFilter{Query: "cache"})
	if err != nil || len(list) != 1 {
		t.Fatalf("search = %v, %v", list, err)
	}
	if err := st.SetThreadPinned(th.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetThreadArchived(th.ID, true); err != nil {
		t.Fatal(err)
	}
	active, _ := st.ListThreads(domain.ThreadFilter{})
	if len(active) != 0 {
		t.Fatalf("archived thread leaked into active list: %v", active)
	}
	archived, _ := st.ListThreads(domain.ThreadFilter{OnlyArchived: true})
	if len(archived) != 1 || !archived[0].Pinned {
		t.Fatalf("archived = %+v", archived)
	}
}

func TestForkAndDeleteMessages(t *testing.T) {
	st := testStore(t)
	th, _ := st.CreateThread(domain.Thread{Title: "Base"})
	for i := 0; i < 3; i++ {
		_, err := st.AppendMessage(domain.Message{
			ThreadID: th.ID, Role: domain.RoleUser,
			Parts: []domain.Part{domain.TextPart("turn")},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	fork, err := st.ForkThread(th.ID, 2, "Copy")
	if err != nil {
		t.Fatal(err)
	}
	if fork.ID == th.ID || fork.ParentID != th.ID {
		t.Fatalf("fork = %+v", fork)
	}
	msgs, _ := st.ListMessages(fork.ID)
	if len(msgs) != 2 {
		t.Fatalf("fork messages = %d", len(msgs))
	}
	if err := st.DeleteMessagesFrom(th.ID, 1); err != nil {
		t.Fatal(err)
	}
	msgs, _ = st.ListMessages(th.ID)
	if len(msgs) != 1 {
		t.Fatalf("after rewind = %d", len(msgs))
	}
	th, _ = st.GetThread(th.ID)
	if th.MessageCount != 1 {
		t.Fatalf("count after rewind = %d", th.MessageCount)
	}
}

func TestProfilesAndUsage(t *testing.T) {
	st := testStore(t)
	p, err := st.ActiveProfile()
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != domain.ProfileDemo {
		t.Fatalf("default profile = %+v", p)
	}
	second, err := st.CreateProfile(domain.Profile{Name: "Work", Kind: domain.ProfileOpenAI, APIKey: "k",
		Efforts: []string{"low", "max"}, DefaultEffort: "max"})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := st.GetProfile(second.ID)
	if err != nil || len(stored.Efforts) != 2 || stored.DefaultEffort != "max" ||
		!stored.SupportsEffort("max") || stored.SupportsEffort("high") {
		t.Fatalf("profile levels = %+v, %v", stored, err)
	}
	if err := st.SetActiveProfile(second.ID); err != nil {
		t.Fatal(err)
	}
	active, _ := st.ActiveProfile()
	if active.ID != second.ID {
		t.Fatalf("active = %+v", active)
	}
	if err := st.RecordUsage(domain.UsageRecord{Model: "m", Usage: domain.Usage{Input: 10, Output: 5}}); err != nil {
		t.Fatal(err)
	}
	sum, err := st.SummarizeUsage(7)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Input != 10 || sum.Output != 5 || sum.ModelCalls != 1 {
		t.Fatalf("usage = %+v", sum)
	}
	if len(sum.ByDay) != 1 || len(sum.ByModel) != 1 {
		t.Fatalf("usage groups = %+v", sum)
	}
}

func TestPluginState(t *testing.T) {
	st := testStore(t)
	if err := st.SetPluginEnabled("x", false); err != nil {
		t.Fatal(err)
	}
	recs, err := st.ListPluginRecords()
	if err != nil || recs["x"].Enabled {
		t.Fatalf("records = %+v, %v", recs, err)
	}
	if err := st.SetPluginValue("x", "k", "v"); err != nil {
		t.Fatal(err)
	}
	if v, ok := st.PluginValue("x", "k"); !ok || v != "v" {
		t.Fatalf("plugin value = %q, %v", v, ok)
	}
}

func TestAutomations(t *testing.T) {
	st := testStore(t)
	au, err := st.CreateAutomation(domain.Automation{
		Title: "Nightly", Prompt: "Check deps", Workspace: `C:\work`,
		Schedule: domain.ScheduleInterval, IntervalMinutes: 60, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if au.ID == "" || au.ApprovalMode != domain.ApprovalBuild {
		t.Fatalf("automation = %+v", au)
	}
	au.IntervalMinutes = 120
	if err := st.UpdateAutomation(au); err != nil {
		t.Fatal(err)
	}
	next := domain.Now().Add(time.Hour)
	if err := st.MarkAutomationRun(au.ID, domain.Now(), next); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetAutomation(au.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RunCount != 1 || got.IntervalMinutes != 120 || got.NextRunAt.IsZero() {
		t.Fatalf("after run = %+v", got)
	}
	list, err := st.ListAutomations()
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}
	if err := st.SetAutomationEnabled(au.ID, false); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetAutomation(au.ID)
	if got.Enabled {
		t.Fatal("automation still enabled")
	}
	if err := st.DeleteAutomation(au.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetAutomation(au.ID); err != ErrNotFound {
		t.Fatalf("get after delete = %v", err)
	}
}
