package permission

import (
	"database/sql"
	"fmt"
	"time"

	"poietica/internal/agent/core"
)

// RuleStore persists remembered decisions. The project scope is the normal
// one ("always allow in this project"); global and session scopes exist for
// policy packs and tests.
type RuleStore interface {
	List(project string) ([]Rule, error)
	Add(Rule) (Rule, error)
	Delete(id string) error
}

// SQLiteRuleStore implements RuleStore on the shared database.
type SQLiteRuleStore struct{ db *sql.DB }

// NewSQLiteRuleStore wraps a database handle.
func NewSQLiteRuleStore(db *sql.DB) *SQLiteRuleStore { return &SQLiteRuleStore{db: db} }

// List returns global, project, and session rules applicable to project.
func (s *SQLiteRuleStore) List(project string) ([]Rule, error) {
	rows, err := s.db.Query(`SELECT id, scope, project, tool, pattern, decision, reason, created_at
		FROM permission_rules WHERE scope='global' OR (scope='project' AND project=?) OR (scope='session' AND project=?)
		ORDER BY created_at`, project, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		var r Rule
		var created int64
		if err := rows.Scan(&r.ID, &r.Scope, &r.Project, &r.Tool, &r.Pattern, &r.Decision, &r.Reason, &created); err != nil {
			return nil, err
		}
		r.CreatedAt = time.UnixMilli(created)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Add inserts a rule.
func (s *SQLiteRuleStore) Add(r Rule) (Rule, error) {
	if r.ID == "" {
		r.ID = core.NewID("perm")
	}
	if r.Scope == "" {
		r.Scope = "project"
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now()
	}
	if r.Decision == "" {
		r.Decision = Allow
	}
	_, err := s.db.Exec(`INSERT INTO permission_rules
		(id, scope, project, tool, pattern, decision, reason, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Scope, r.Project, r.Tool, r.Pattern, string(r.Decision), r.Reason, r.CreatedAt.UnixMilli())
	if err != nil {
		return Rule{}, fmt.Errorf("add permission rule: %w", err)
	}
	return r, nil
}

// Delete removes a rule.
func (s *SQLiteRuleStore) Delete(id string) error {
	_, err := s.db.Exec(`DELETE FROM permission_rules WHERE id=?`, id)
	return err
}

// MemoryRuleStore is an in-memory store for tests and side sessions.
type MemoryRuleStore struct{ rules []Rule }

// NewMemoryRuleStore returns an empty store.
func NewMemoryRuleStore() *MemoryRuleStore { return &MemoryRuleStore{} }

// List implements RuleStore.
func (s *MemoryRuleStore) List(project string) ([]Rule, error) {
	var out []Rule
	for _, r := range s.rules {
		if r.Scope == "global" || (r.Scope == "project" && r.Project == project) || (r.Scope == "session" && r.Project == project) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Add implements RuleStore.
func (s *MemoryRuleStore) Add(r Rule) (Rule, error) {
	if r.ID == "" {
		r.ID = core.NewID("perm")
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now()
	}
	s.rules = append(s.rules, r)
	return r, nil
}

// Delete implements RuleStore.
func (s *MemoryRuleStore) Delete(id string) error {
	out := s.rules[:0]
	for _, r := range s.rules {
		if r.ID != id {
			out = append(out, r)
		}
	}
	s.rules = out
	return nil
}
