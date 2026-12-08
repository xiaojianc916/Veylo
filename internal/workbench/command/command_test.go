package command_test

import (
	"context"
	"testing"

	"veylo/internal/workbench/command"
	"veylo/internal/workbench/slot"
)

func TestAddLookupInvoke(t *testing.T) {
	r := command.New()
	ran := false
	if err := r.Add(command.Command{
		ID: "conversation.new", Title: "New Thread", Category: "Conversation",
		Keys: []string{"CmdOrCtrl+N"},
		Run:  func(context.Context, command.Args) error { ran = true; return nil },
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := r.Invoke(context.Background(), "conversation.new", command.Args{}); err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if !ran {
		t.Fatal("command did not run")
	}
	if _, ok := r.Lookup("missing"); ok {
		t.Fatal("Lookup found an unregistered command")
	}
}

func TestDuplicateIDRejected(t *testing.T) {
	r := command.New()
	c := command.Command{ID: "a.b", Title: "A"}
	if err := r.Add(c); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(c); err == nil {
		t.Fatal("duplicate command accepted")
	}
}

func TestKeyConflictsAreReported(t *testing.T) {
	r := command.New()
	_ = r.Add(command.Command{ID: "a.one", Title: "One", Keys: []string{"CmdOrCtrl+K"}})
	_ = r.Add(command.Command{ID: "b.two", Title: "Two", Keys: []string{"Shift+CmdOrCtrl+K"}})
	_ = r.Add(command.Command{ID: "c.three", Title: "Three", Keys: []string{"CmdOrCtrl+K"}})
	conflicts := r.Conflicts()
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %+v", conflicts)
	}
	if conflicts[0].Second != "c.three" {
		t.Fatalf("conflict = %+v", conflicts[0])
	}
}

func TestAvailableHonoursWhen(t *testing.T) {
	r := command.New()
	_ = r.Add(command.Command{ID: "a.always", Title: "Always"})
	_ = r.Add(command.Command{ID: "b.thread", Title: "Thread only", When: "thread.active"})
	active := slot.ContextFrom("t1", "", map[string]string{"thread.active": "true"})
	if got := r.Available(active); len(got) != 2 {
		t.Fatalf("active = %v", got)
	}
	if got := r.Available(slot.Context{}); len(got) != 1 || got[0].ID != "a.always" {
		t.Fatalf("inactive = %v", got)
	}
}

func TestBadWhenRejected(t *testing.T) {
	r := command.New()
	if err := r.Add(command.Command{ID: "a.b", Title: "A", When: "thread.active &&"}); err == nil {
		t.Fatal("invalid When accepted")
	}
}

func TestPaletteItemsCarryShortcuts(t *testing.T) {
	r := command.New()
	_ = r.Add(command.Command{ID: "a.save", Title: "Save", Category: "File", Keys: []string{"CmdOrCtrl+S"}})
	items := r.PaletteItems(slot.Context{})
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Shortcut.Key == 0 {
		t.Fatal("shortcut key was not parsed")
	}
	if items[0].Detail != "File" {
		t.Fatalf("detail = %q", items[0].Detail)
	}
}

func TestFreeze(t *testing.T) {
	r := command.New()
	r.Freeze()
	if err := r.Add(command.Command{ID: "a.b", Title: "A"}); err == nil {
		t.Fatal("frozen registry accepted a command")
	}
}

// TestSetKeysRebindingAfterFreeze checks plan 7.2: a user's rebinding reaches
// the registry after its contributions froze, and the conflict list follows.
func TestSetKeysRebindingAfterFreeze(t *testing.T) {
	r := command.New()
	_ = r.Add(command.Command{ID: "app.new", Title: "New", Keys: []string{"CmdOrCtrl+N"}})
	_ = r.Add(command.Command{ID: "app.dock", Title: "Dock", Keys: []string{"CmdOrCtrl+B"}})
	r.Freeze()
	if err := r.SetKeys("app.new", []string{"CmdOrCtrl+Alt+N"}); err != nil {
		t.Fatalf("SetKeys: %v", err)
	}
	if _, ok := r.ForAccelerator("CmdOrCtrl+Alt+N"); !ok {
		t.Fatal("rebound accelerator not registered")
	}
	if _, ok := r.ForAccelerator("CmdOrCtrl+N"); ok {
		t.Fatal("old accelerator still registered")
	}
	if err := r.SetKeys("app.dock", []string{"CmdOrCtrl+Alt+N"}); err != nil {
		t.Fatalf("SetKeys: %v", err)
	}
	if conflicts := r.Conflicts(); len(conflicts) != 1 {
		t.Fatalf("conflicts = %+v", conflicts)
	}
	if err := r.SetKeys("missing.command", nil); err == nil {
		t.Fatal("unknown command accepted")
	}
}
