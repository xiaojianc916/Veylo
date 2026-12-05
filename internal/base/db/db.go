// Package db owns the single SQLite database: opening it with the pragmas the
// app relies on, a write connection plus a read pool, per-module migrations,
// and the backup that runs before any migration.
//
// WAL with synchronous=FULL is deliberate. Events are committed in batches
// (see the session actor), so the durability cost is a few commits per second,
// while a crash can never lose a tool.started event that the recovery rules
// depend on.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"poietica/internal/kit/errs"
)

// Options configures Open.
type Options struct {
	// Path is the database file.
	Path string
	// BusyTimeout is how long a statement waits for the write lock. Zero
	// means five seconds.
	BusyTimeout time.Duration
}

// DB is the database handle: one writer, a small read pool.
type DB struct {
	path     string
	write    *sql.DB
	read     *sql.DB
	readOnly bool
	closeMu  sync.Once
}

// Open opens the database, creating it if needed. The caller is responsible
// for applying migrations (see Migrate).
func Open(ctx context.Context, o Options) (*DB, error) {
	busy := o.BusyTimeout
	if busy <= 0 {
		busy = 5 * time.Second
	}
	if err := os.MkdirAll(filepath.Dir(o.Path), 0o755); err != nil {
		return nil, fmt.Errorf("db: create directory: %w", err)
	}

	write, err := openConn(o.Path, false, busy, 1)
	if err != nil {
		return nil, err
	}
	read, err := openConn(o.Path, true, busy, 4)
	if err != nil {
		write.Close()
		return nil, err
	}
	return &DB{path: o.Path, write: write, read: read}, nil
}

func openConn(path string, readPool bool, busy time.Duration, maxConns int) (*sql.DB, error) {
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busy.Milliseconds()))
	q.Add("_pragma", "foreign_keys(1)")
	if readPool {
		// The read pool never writes; query_only makes that explicit and lets
		// SQLite skip the write lock entirely.
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "synchronous(FULL)")
	}
	dsn := "file:" + filepath.ToSlash(path) + "?" + q.Encode()
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("db: open %s: %w", path, err)
	}
	conn.SetMaxOpenConns(maxConns)
	conn.SetMaxIdleConns(maxConns)
	conn.SetConnMaxLifetime(0)
	if err := conn.PingContext(context.Background()); err != nil {
		conn.Close()
		return nil, fmt.Errorf("db: ping %s: %w", path, err)
	}
	return conn, nil
}

// OpenReadOnly opens an existing database for reading. It does not create the
// file: a missing database is an error, because read-only mode exists for the
// "newer schema" case where the data is already there.
func OpenReadOnly(ctx context.Context, o Options) (*DB, error) {
	busy := o.BusyTimeout
	if busy <= 0 {
		busy = 5 * time.Second
	}
	if _, err := os.Stat(o.Path); err != nil {
		return nil, errs.E(fmt.Errorf("db: %w", err), "open %s read-only", o.Path)
	}
	q := url.Values{}
	q.Add("mode", "ro")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busy.Milliseconds()))
	q.Add("_pragma", "query_only(1)")
	dsn := "file:" + filepath.ToSlash(o.Path) + "?" + q.Encode()
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("db: open %s read-only: %w", o.Path, err)
	}
	conn.SetMaxOpenConns(4)
	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("db: ping %s read-only: %w", o.Path, err)
	}
	return &DB{path: o.Path, write: conn, read: conn, readOnly: true}, nil
}

// Path returns the database file.
func (d *DB) Path() string { return d.path }

// ReadOnly reports whether the database was opened for reading only, which
// happens when its schema is newer than this build.
func (d *DB) ReadOnly() bool { return d.readOnly }

// Write returns the write handle. Only the session actor and services may use
// it; view code never does.
func (d *DB) Write() *sql.DB { return d.write }

// Read returns the read pool.
func (d *DB) Read() *sql.DB { return d.read }

// Tx runs fn in a write transaction, rolling back on error. It refuses to run
// on a read-only database.
func (d *DB) Tx(ctx context.Context, fn func(*sql.Tx) error) error {
	if d.readOnly {
		return errs.ErrReadOnly
	}
	tx, err := d.write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit: %w", err)
	}
	return nil
}

// Close checkpoints the WAL and closes both handles.
func (d *DB) Close() error {
	var first error
	d.closeMu.Do(func() {
		if !d.readOnly {
			if _, err := d.write.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil && first == nil {
				first = err
			}
		}
		if err := d.write.Close(); err != nil && first == nil {
			first = err
		}
		if d.read != d.write {
			if err := d.read.Close(); err != nil && first == nil {
				first = err
			}
		}
	})
	return first
}

// Classify maps driver errors onto the shared sentinels so callers can react
// without importing the driver.
func Classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return errs.ErrNotFound
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "UNIQUE constraint failed"):
		return fmt.Errorf("%w: %v", errs.ErrConflict, err)
	case strings.Contains(msg, "FOREIGN KEY constraint failed"):
		return fmt.Errorf("%w: %v", errs.ErrInvalid, err)
	case strings.Contains(msg, "database is locked"):
		return fmt.Errorf("%w: %v", errs.ErrConflict, err)
	}
	return err
}

// GetMeta reads a value from schema_meta. It returns "" when the key is
// absent.
func (d *DB) GetMeta(ctx context.Context, key string) (string, error) {
	var v string
	err := d.read.QueryRowContext(ctx, `SELECT value FROM schema_meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", Classify(err)
	}
	return v, nil
}
