package grant

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"veylo/internal/base/db"
	"veylo/internal/kit/clock"
)

func openTestStore(t *testing.T) (*Store, *db.Handle) {
	t.Helper()
	dir := t.TempDir()
	handle, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path:       filepath.Join(dir, "test.db"),
		BackupDir:  filepath.Join(dir, "backups"),
		Migrations: Migrations(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { handle.Close() })
	return New(handle.DB, clock.NewFake(time.Unix(1700000000, 0))), handle
}

func TestPendingBeforeConsent(t *testing.T) {
	store, _ := openTestStore(t)
	ctx := context.Background()
	pending, err := store.Pending(ctx, "acme.github", "1.0.0", []string{"storage", "agent:tools"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 2 {
		t.Fatalf("pending = %v", pending)
	}
}

func TestApproveThenUpdateAddsOne(t *testing.T) {
	store, _ := openTestStore(t)
	ctx := context.Background()
	if err := store.Approve(ctx, "acme.github", "1.0.0", []string{"storage", "agent:tools", "storage"}); err != nil {
		t.Fatal(err)
	}
	g, ok, err := store.Get(ctx, "acme.github")
	if err != nil || !ok {
		t.Fatalf("get: %v ok=%v", err, ok)
	}
	if len(g.Permissions) != 2 || g.Version != "1.0.0" {
		t.Fatalf("grant = %+v", g)
	}
	if g.GrantedAt.Unix() != 1700000000 {
		t.Fatalf("granted at %v", g.GrantedAt)
	}
	pending, err := store.Pending(ctx, "acme.github", "1.1.0", []string{"storage", "agent:tools", "net:api.github.com"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0] != "net:api.github.com" {
		t.Fatalf("pending = %v", pending)
	}
	// The same set at a new version needs no new consent: an update that does
	// not widen permissions runs unattended.
	pending, err = store.Pending(ctx, "acme.github", "1.1.0", []string{"agent:tools", "storage"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending = %v", pending)
	}
}

func TestRevoke(t *testing.T) {
	store, _ := openTestStore(t)
	ctx := context.Background()
	if err := store.Approve(ctx, "acme.github", "1.0.0", []string{"storage"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Revoke(ctx, "acme.github"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get(ctx, "acme.github"); ok {
		t.Fatal("grant survived revoke")
	}
	all, err := store.All(ctx)
	if err != nil || len(all) != 0 {
		t.Fatalf("all = %v err %v", all, err)
	}
}

func TestAllListsSorted(t *testing.T) {
	store, _ := openTestStore(t)
	ctx := context.Background()
	for _, id := range []string{"zeta.one", "acme.two"} {
		if err := store.Approve(ctx, id, "1.0.0", []string{"storage"}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := store.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].PluginID != "acme.two" {
		t.Fatalf("all = %+v", all)
	}
}
