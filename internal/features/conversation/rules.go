package conversation

import (
	"context"
	"database/sql"
	"strings"

	"veylo/internal/agent/policy"
	"veylo/internal/base/db"
	"veylo/internal/kit/id"
)

// RuleStore persists permission rules over SQLite. The agent's policy package
// depends on the port; this is the implementation the composition root injects.
// Scope decides the row's owner: session rows disappear with their thread, user
// rows live with empty session and workspace, workspace rows name the root.
type RuleStore struct{ db *db.DB }

func NewRuleStore(d *db.DB) *RuleStore { return &RuleStore{db: d} }

// Rules returns every rule that applies to a session and workspace: the
// session's own rules, the workspace's rules and the user's rules. Workspace
// rules are only loaded for the workspace the session belongs to, so one
// folder's deny rules never leak into another.
func (s *RuleStore) Rules(session, workspace string) ([]policy.Rule, error) {
	rows, err := s.db.Read().QueryContext(context.Background(),
		`SELECT id, text, action, scope, dialect FROM permission_rules
		 WHERE (scope = 'session' AND session = ?)
		    OR (scope = 'workspace' AND workspace = ?)
		    OR scope = 'user'
		 ORDER BY created_at, id`, session, workspace)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []policy.Rule
	for rows.Next() {
		var r policy.Rule
		var action, scope string
		if err := rows.Scan(&r.ID, &r.Text, &action, &scope, &r.Dialect); err != nil {
			return nil, db.Classify(err)
		}
		if !decodeAction(action, &r.Action) || !decodeScope(scope, &r.Scope) {
			continue // an unknown row is not a reason to widen access
		}
		out = append(out, r)
	}
	return out, db.Classify(rows.Err())
}

// Add stores a rule. The session and workspace arguments come from the caller
// that observed the decision; a rule's own Scope wins, so a user rule is never
// tied to one session.
func (s *RuleStore) Add(session, workspace string, rule policy.Rule) error {
	if rule.ID == "" {
		rule.ID = string(id.New())
	}
	if err := policy.ValidateRule(rule); err != nil {
		return err
	}
	scope := encodeScope(rule.Scope)
	switch rule.Scope {
	case policy.ScopeSession:
		workspace = ""
	case policy.ScopeUser:
		session, workspace = "", ""
	}
	_, err := s.db.Write().ExecContext(context.Background(),
		`INSERT OR REPLACE INTO permission_rules
			(id, session, workspace, scope, text, action, dialect, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, strftime('%s','now'))`,
		rule.ID, session, workspace, scope, rule.Text, encodeAction(rule.Action), rule.Dialect)
	return db.Classify(err)
}

// Delete removes one rule by ID.
func (s *RuleStore) Delete(ruleID string) error {
	_, err := s.db.Write().ExecContext(context.Background(),
		`DELETE FROM permission_rules WHERE id = ?`, ruleID)
	return db.Classify(err)
}

// UserRules lists the rules the user manages, newest first, for the settings
// page.
func (s *RuleStore) UserRules() ([]policy.Rule, error) {
	rows, err := s.db.Read().QueryContext(context.Background(),
		`SELECT id, text, action, scope, dialect FROM permission_rules
		 WHERE scope = 'user' ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []policy.Rule
	for rows.Next() {
		var r policy.Rule
		var action, scope string
		if err := rows.Scan(&r.ID, &r.Text, &action, &scope, &r.Dialect); err != nil {
			return nil, db.Classify(err)
		}
		if !decodeAction(action, &r.Action) || !decodeScope(scope, &r.Scope) {
			continue
		}
		out = append(out, r)
	}
	return out, db.Classify(rows.Err())
}

// deleteSessionRules removes the rules a thread remembered. Called when the
// thread is deleted so session-scoped rows never outlive their conversation.
func (s *RuleStore) deleteSessionRules(ctx context.Context, tx *sql.Tx, session string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM permission_rules WHERE session = ?`, session)
	return err
}

// copySessionRules gives a fork the source thread's remembered rules. A fork is
// an independent conversation, so the rows are new and the source is untouched.
func (s *RuleStore) copySessionRules(ctx context.Context, from, to string) error {
	rows, err := s.db.Read().QueryContext(ctx,
		`SELECT text, action, dialect FROM permission_rules WHERE scope = 'session' AND session = ?`, from)
	if err != nil {
		return db.Classify(err)
	}
	defer rows.Close()
	type rule struct{ text, action, dialect string }
	var rules []rule
	for rows.Next() {
		var r rule
		if err := rows.Scan(&r.text, &r.action, &r.dialect); err != nil {
			return db.Classify(err)
		}
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		return db.Classify(err)
	}
	for _, r := range rules {
		if _, err := s.db.Write().ExecContext(ctx,
			`INSERT INTO permission_rules (id, session, workspace, scope, text, action, dialect, created_at)
			 VALUES (?, ?, '', 'session', ?, ?, ?, strftime('%s','now'))`,
			string(id.New()), to, r.text, r.action, r.dialect); err != nil {
			return db.Classify(err)
		}
	}
	return nil
}

func encodeAction(a policy.Action) string {
	switch a {
	case policy.ActionAsk:
		return "ask"
	case policy.ActionDeny:
		return "deny"
	}
	return "allow"
}

func decodeAction(s string, a *policy.Action) bool {
	switch s {
	case "allow":
		*a = policy.ActionAllow
	case "ask":
		*a = policy.ActionAsk
	case "deny":
		*a = policy.ActionDeny
	default:
		return false
	}
	return true
}

func encodeScope(s policy.Scope) string {
	switch s {
	case policy.ScopeWorkspace:
		return "workspace"
	case policy.ScopeUser:
		return "user"
	}
	return "session"
}

func decodeScope(s string, sc *policy.Scope) bool {
	switch s {
	case "session":
		*sc = policy.ScopeSession
	case "workspace":
		*sc = policy.ScopeWorkspace
	case "user":
		*sc = policy.ScopeUser
	default:
		return false
	}
	return true
}

// NormalizeRule trims a rule's text so a pasted line with whitespace still
// parses; the stored form is what the settings page shows.
func NormalizeRule(text string) string { return strings.TrimSpace(text) }
