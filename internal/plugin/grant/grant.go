// Package grant records plugin permission consent.
//
// Consent is per plugin and per version. An update that asks for permissions
// the user has not approved yet is not run: the old version keeps working until
// the user agrees (plan §6.5). The store keeps the approved set as data, so the
// diff is a set operation and not a string comparison.
package grant

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"time"

	"veylo/internal/base/db"
	"veylo/internal/kit/clock"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migrations returns this package's tables.
func Migrations() []db.Migration {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		panic(err)
	}
	var out []db.Migration
	for _, e := range entries {
		data, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			panic(err)
		}
		out = append(out, db.Migration{
			Module: "plugin_grant", Version: len(out) + 1, Name: e.Name(), SQL: string(data),
		})
	}
	return out
}

// Grant is one plugin's consent.
type Grant struct {
	PluginID    string
	Version     string
	Permissions []string
	GrantedAt   time.Time
}

// Store persists consent.
type Store struct {
	db    *db.DB
	clock clock.Clock
}

// New returns a store. A nil clock uses wall time.
func New(d *db.DB, c clock.Clock) *Store {
	if c == nil {
		c = clock.Real{}
	}
	return &Store{db: d, clock: c}
}

// Approve records consent for a version and its permission set, replacing any
// earlier row. Approving a smaller set is how a user revokes a permission the
// plugin no longer needs.
func (s *Store) Approve(ctx context.Context, pluginID, version string, permissions []string) error {
	if pluginID == "" {
		return errors.New("grant: empty plugin id")
	}
	encoded, err := json.Marshal(dedup(permissions))
	if err != nil {
		return err
	}
	_, err = s.db.Write().ExecContext(ctx, `
		INSERT INTO plugin_grants (plugin_id, version, permissions, granted_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(plugin_id) DO UPDATE SET
			version = excluded.version,
			permissions = excluded.permissions,
			granted_at = excluded.granted_at`,
		pluginID, version, string(encoded), s.clock.Now().Unix())
	return err
}

// Get returns a plugin's consent, if any.
func (s *Store) Get(ctx context.Context, pluginID string) (Grant, bool, error) {
	var (
		g       Grant
		perms   string
		granted int64
	)
	err := s.db.Read().QueryRowContext(ctx,
		`SELECT plugin_id, version, permissions, granted_at FROM plugin_grants WHERE plugin_id = ?`,
		pluginID).Scan(&g.PluginID, &g.Version, &perms, &granted)
	if errors.Is(err, sql.ErrNoRows) {
		return Grant{}, false, nil
	}
	if err != nil {
		return Grant{}, false, err
	}
	if err := json.Unmarshal([]byte(perms), &g.Permissions); err != nil {
		return Grant{}, false, err
	}
	g.GrantedAt = time.Unix(granted, 0)
	return g, true, nil
}

// Pending returns the permissions of a candidate version that the user has not
// approved yet, in the order the manifest declared them. An empty result means
// the new version may run.
func (s *Store) Pending(ctx context.Context, pluginID, version string, permissions []string) ([]string, error) {
	g, ok, err := s.Get(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return dedup(permissions), nil
	}
	approved := map[string]bool{}
	for _, p := range g.Permissions {
		approved[p] = true
	}
	var out []string
	for _, p := range permissions {
		if !approved[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

// Revoke removes consent, which an uninstall does so a reinstall asks again.
func (s *Store) Revoke(ctx context.Context, pluginID string) error {
	_, err := s.db.Write().ExecContext(ctx, `DELETE FROM plugin_grants WHERE plugin_id = ?`, pluginID)
	return err
}

// All returns every consent, for the management page.
func (s *Store) All(ctx context.Context) ([]Grant, error) {
	rows, err := s.db.Read().QueryContext(ctx,
		`SELECT plugin_id, version, permissions, granted_at FROM plugin_grants ORDER BY plugin_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Grant
	for rows.Next() {
		var (
			g       Grant
			perms   string
			granted int64
		)
		if err := rows.Scan(&g.PluginID, &g.Version, &perms, &granted); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(perms), &g.Permissions); err != nil {
			return nil, err
		}
		g.GrantedAt = time.Unix(granted, 0)
		out = append(out, g)
	}
	return out, rows.Err()
}

// dedup removes duplicates while keeping the manifest's order.
func dedup(list []string) []string {
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, s := range list {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
