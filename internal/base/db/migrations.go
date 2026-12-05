package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"poietica/internal/kit/jsonx"
)

// Migration is one versioned statement group owned by a module. Modules
// number their own versions from 1; the migrator applies them in module order
// and version order, so adding a module never renumbers another's history.
type Migration struct {
	Module  string // owns the tables; also the schema_migrations namespace
	Version int    // starts at 1, increases by one
	Name    string // short description, for diagnostics
	SQL     string // one or more statements, applied in a transaction
}

// Valid reports whether the migration is complete enough to apply.
func (m Migration) Valid() bool {
	return m.Module != "" && m.Version > 0 && m.SQL != ""
}

// Migrator applies module migrations to a database.
type Migrator struct {
	db   *DB
	mods []Migration
}

// NewMigrator validates mods and returns a migrator. It does not touch the
// database; call Migrate for that.
func NewMigrator(d *DB, mods []Migration) (*Migrator, error) {
	seen := make(map[string]map[int]bool, len(mods))
	for _, m := range mods {
		if !m.Valid() {
			return nil, fmt.Errorf("db: invalid migration %+v", m)
		}
		if seen[m.Module] == nil {
			seen[m.Module] = map[int]bool{}
		}
		if seen[m.Module][m.Version] {
			return nil, fmt.Errorf("db: module %s has two migrations for version %d", m.Module, m.Version)
		}
		seen[m.Module][m.Version] = true
	}
	sorted := append([]Migration(nil), mods...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Module != sorted[j].Module {
			return sorted[i].Module < sorted[j].Module
		}
		return sorted[i].Version < sorted[j].Version
	})
	return &Migrator{db: d, mods: sorted}, nil
}

// ProgramModules returns the highest version this build knows per module.
// The database records the same map; a database entry that is higher means the
// database was written by a newer build.
func (m *Migrator) ProgramModules() map[string]int {
	out := map[string]int{}
	for _, mod := range m.mods {
		if mod.Version > out[mod.Module] {
			out[mod.Module] = mod.Version
		}
	}
	return out
}

// ensureMeta creates the bookkeeping tables. They are the migrator's own, not
// any module's.
func (m *Migrator) ensureMeta(ctx context.Context) error {
	_, err := m.db.write.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
	module     TEXT NOT NULL,
	version    INTEGER NOT NULL,
	name       TEXT NOT NULL DEFAULT '',
	applied_at TEXT NOT NULL,
	PRIMARY KEY (module, version)
);
CREATE TABLE IF NOT EXISTS schema_meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);`)
	if err != nil {
		return Classify(err)
	}
	return nil
}

// applied returns the versions already applied per module.
func (m *Migrator) applied(ctx context.Context) (map[string]map[int]bool, error) {
	rows, err := m.db.read.QueryContext(ctx, `SELECT module, version FROM schema_migrations`)
	if err != nil {
		return nil, Classify(err)
	}
	defer rows.Close()
	out := map[string]map[int]bool{}
	for rows.Next() {
		var mod string
		var v int
		if err := rows.Scan(&mod, &v); err != nil {
			return nil, Classify(err)
		}
		if out[mod] == nil {
			out[mod] = map[int]bool{}
		}
		out[mod][v] = true
	}
	return out, Classify(rows.Err())
}

// Pending returns the migrations this build has that the database does not.
// It returns an empty slice when the database is already current, and the full
// list on a fresh database.
func (m *Migrator) Pending(ctx context.Context) ([]Migration, error) {
	if err := m.ensureMeta(ctx); err != nil {
		return nil, err
	}
	have, err := m.applied(ctx)
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, mod := range m.mods {
		if !have[mod.Module][mod.Version] {
			out = append(out, mod)
		}
	}
	return out, nil
}

// NewerModules reports database modules whose version is higher than this
// build knows. A non-empty result means the database belongs to a newer build
// and must be opened read-only (see OpenWithMigrations).
func (m *Migrator) NewerModules(ctx context.Context) (map[string]int, error) {
	if err := m.ensureMeta(ctx); err != nil {
		return nil, err
	}
	raw, err := m.db.GetMeta(ctx, "modules")
	if err != nil || raw == "" {
		return nil, err
	}
	stored, err := jsonx.Decode[map[string]int]([]byte(raw))
	if err != nil {
		return nil, fmt.Errorf("db: read schema module versions: %w", err)
	}
	known := m.ProgramModules()
	out := map[string]int{}
	for mod, v := range stored {
		if v > known[mod] {
			out[mod] = v
		}
	}
	return out, nil
}

// Migrate applies pending migrations. Before the first one it calls backup
// with the number of migrations about to run; a nil backup skips the copy
// (tests do this; the app always passes one).
func (m *Migrator) Migrate(ctx context.Context, backup func(pending int) error) (applied []Migration, err error) {
	pending, err := m.Pending(ctx)
	if err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return nil, nil
	}
	if backup != nil {
		if err := backup(len(pending)); err != nil {
			return nil, fmt.Errorf("db: backup before migration: %w", err)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, mod := range pending {
		if err := m.applyOne(ctx, mod, now); err != nil {
			return applied, fmt.Errorf("db: apply %s/%d %s: %w", mod.Module, mod.Version, mod.Name, err)
		}
		applied = append(applied, mod)
	}
	if err := m.recordModules(ctx); err != nil {
		return applied, err
	}
	return applied, nil
}

func (m *Migrator) applyOne(ctx context.Context, mod Migration, at string) error {
	return m.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, mod.SQL); err != nil {
			return Classify(err)
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (module, version, name, applied_at) VALUES (?, ?, ?, ?)`,
			mod.Module, mod.Version, mod.Name, at)
		return Classify(err)
	})
}

// recordModules stores the program's module versions so a later, older build
// can detect that it must not write.
func (m *Migrator) recordModules(ctx context.Context) error {
	raw, err := json.Marshal(m.ProgramModules())
	if err != nil {
		return err
	}
	_, err = m.db.write.ExecContext(ctx,
		`INSERT INTO schema_meta (key, value) VALUES ('modules', ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(raw))
	return Classify(err)
}
