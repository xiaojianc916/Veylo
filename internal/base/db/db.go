// WAL with synchronous=FULL is deliberate: events are committed in batches, so
// durability costs a few commits per second while a crash cannot lose a
// tool.started event that the recovery rules depend on.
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

	"veylo/internal/kit/errs"
)

type Options struct {
	Path        string
	BusyTimeout time.Duration
}

type DB struct {
	path     string
	write    *sql.DB
	read     *sql.DB
	readOnly bool
	closeMu  sync.Once
}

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

func (d *DB) Path() string { return d.path }

func (d *DB) ReadOnly() bool { return d.readOnly }

// Write returns the write handle. Only the session actor and services may use
// it; view code never does.
func (d *DB) Write() *sql.DB { return d.write }

func (d *DB) Read() *sql.DB { return d.read }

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
