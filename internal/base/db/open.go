package db

import (
	"context"
	"fmt"
)

// OpenOptions is everything the composition root needs to bring the database
// up: the file, where backups go, and the migrations this build knows.
type OpenOptions struct {
	Path       string
	BackupDir  string
	BackupKeep int
	Migrations []Migration
	// OnBackup is called before a migration with the backup file path. The app
	// uses it to log; tests may leave it nil.
	OnBackup func(path string, pending int)
}

// Handle is an open database plus what happened while opening it.
type Handle struct {
	*DB
	// Applied lists the migrations this call ran. Empty on a current database.
	Applied []Migration
	// Newer is non-empty when the database was written by a newer build; the
	// handle is then read-only.
	Newer map[string]int
}

// OpenWithMigrations opens the database, checks for a newer schema, backs up
// before migrating, applies pending migrations and records this build's module
// versions.
//
// A database newer than this build is reopened read-only instead of migrated:
// an old build must never rewrite a new format.
func OpenWithMigrations(ctx context.Context, o OpenOptions) (*Handle, error) {
	if o.Path == "" {
		return nil, fmt.Errorf("db: no database path")
	}
	d, err := Open(ctx, Options{Path: o.Path})
	if err != nil {
		return nil, err
	}
	m, err := NewMigrator(d, o.Migrations)
	if err != nil {
		d.Close()
		return nil, err
	}
	newer, err := m.NewerModules(ctx)
	if err != nil {
		d.Close()
		return nil, err
	}
	if len(newer) > 0 {
		d.Close()
		ro, rerr := OpenReadOnly(ctx, Options{Path: o.Path})
		if rerr != nil {
			return nil, fmt.Errorf("db: newer schema %v and read-only open failed: %w", newer, rerr)
		}
		return &Handle{DB: ro, Newer: newer}, nil
	}

	pending, err := m.Pending(ctx)
	if err != nil {
		d.Close()
		return nil, err
	}
	var backupPath string
	if len(pending) > 0 && o.BackupDir != "" {
		backupPath, err = Backup(ctx, d, o.BackupDir, o.BackupKeep)
		if err != nil {
			d.Close()
			return nil, fmt.Errorf("db: backup before migration: %w", err)
		}
		if o.OnBackup != nil {
			o.OnBackup(backupPath, len(pending))
		}
	}
	applied, err := m.Migrate(ctx, nil)
	if err != nil {
		d.Close()
		return nil, err
	}
	return &Handle{DB: d, Applied: applied}, nil
}
