package db_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"poietica/internal/base/db"
	"poietica/internal/kit/errs"
)

func migrations() []db.Migration {
	return []db.Migration{
		{Module: "a", Version: 1, Name: "init", SQL: `CREATE TABLE a (id TEXT PRIMARY KEY, v TEXT);`},
		{Module: "a", Version: 2, Name: "more", SQL: `ALTER TABLE a ADD COLUMN extra TEXT;`},
		{Module: "b", Version: 1, Name: "other", SQL: `CREATE TABLE b (id TEXT PRIMARY KEY);`},
	}
}

func openTestDB(t *testing.T, dir string, mods []db.Migration) *db.Handle {
	t.Helper()
	ctx := context.Background()
	h, err := db.OpenWithMigrations(ctx, db.OpenOptions{
		Path:       filepath.Join(dir, "test.db"),
		BackupDir:  filepath.Join(dir, "backups"),
		Migrations: mods,
	})
	if err != nil {
		t.Fatalf("OpenWithMigrations: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

func TestMigrateAppliesEverythingOnce(t *testing.T) {
	dir := t.TempDir()
	h := openTestDB(t, dir, migrations())
	if len(h.Applied) != 3 {
		t.Fatalf("applied %d migrations, want 3", len(h.Applied))
	}
	ctx := context.Background()
	if err := h.Tx(ctx, func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("write tx: %v", err)
	}
	if _, err := h.Write().ExecContext(ctx, `INSERT INTO a (id, v) VALUES ('x', 'y')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	// Inserting a duplicate maps onto the shared conflict sentinel.
	_, raw := h.Write().ExecContext(ctx, `INSERT INTO a (id, v) VALUES ('x', 'y')`)
	if !errors.Is(db.Classify(raw), errs.ErrConflict) {
		t.Fatalf("duplicate insert error = %v, want ErrConflict", raw)
	}
	h.Close()

	h2 := openTestDB(t, dir, migrations())
	if len(h2.Applied) != 0 {
		t.Fatalf("second open applied %d migrations, want 0", len(h2.Applied))
	}
}

func TestNewerDatabaseOpensReadOnly(t *testing.T) {
	dir := t.TempDir()
	h := openTestDB(t, dir, migrations())
	if h.Newer != nil {
		t.Fatalf("unexpected newer map: %v", h.Newer)
	}
	h.Close()

	// A build that only knows module a version 1 must not touch the database.
	older := []db.Migration{{Module: "a", Version: 1, Name: "init", SQL: `CREATE TABLE a (id TEXT PRIMARY KEY, v TEXT);`}}
	h2, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path:       filepath.Join(dir, "test.db"),
		Migrations: older,
	})
	if err != nil {
		t.Fatalf("open older build: %v", err)
	}
	defer h2.Close()
	if !h2.ReadOnly() {
		t.Fatal("database written by a newer build opened read-write")
	}
	if h2.Newer["a"] != 2 {
		t.Fatalf("Newer = %v, want a:2", h2.Newer)
	}
	if err := h2.Tx(context.Background(), func(*sql.Tx) error { return nil }); !errors.Is(err, errs.ErrReadOnly) {
		t.Fatalf("write on readonly error = %v, want ErrReadOnly", err)
	}
}

func TestBackupBeforeMigration(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	// First version.
	h := openTestDB(t, dir, migrations()[:1])
	h.Close()

	// Second version: the open must back up the v1 database first.
	var backupPath string
	h2, err := db.OpenWithMigrations(ctx, db.OpenOptions{
		Path:       filepath.Join(dir, "test.db"),
		BackupDir:  filepath.Join(dir, "backups"),
		Migrations: migrations(),
		OnBackup:   func(p string, pending int) { backupPath = p },
	})
	if err != nil {
		t.Fatalf("open v2: %v", err)
	}
	defer h2.Close()
	if backupPath == "" {
		t.Fatal("no backup was taken before migrating")
	}
	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("backup file: %v", err)
	}
}

func TestReadPoolRejectsWrites(t *testing.T) {
	dir := t.TempDir()
	h := openTestDB(t, dir, migrations())
	if _, err := h.Read().ExecContext(context.Background(), `INSERT INTO a (id, v) VALUES ('x','y')`); err == nil {
		t.Fatal("read pool accepted a write")
	}
}

func TestUnclosedColumnsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	h := openTestDB(t, dir, migrations())
	ctx := context.Background()
	if _, err := h.Write().ExecContext(ctx, `INSERT INTO a (id, v, extra) VALUES ('k', 'v', 'e')`); err != nil {
		t.Fatalf("insert with migrated column: %v", err)
	}
	var v string
	if err := h.Read().QueryRowContext(ctx, `SELECT extra FROM a WHERE id = 'k'`).Scan(&v); err != nil {
		t.Fatalf("select: %v", err)
	}
	if v != "e" {
		t.Fatalf("extra = %q", v)
	}
}
