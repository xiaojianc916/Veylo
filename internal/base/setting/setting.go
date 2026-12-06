// Package setting is the settings registry: each module declares its keys,
// their types, defaults and scopes; this package validates values, stores user
// values, reads a trusted workspace's overrides, and resolves the effective
// value.
//
// Scope order is default < user < workspace. A workspace may only override
// keys marked WorkspaceOverridable, and keys marked Restricted can only ever
// be tightened from a workspace file: allowing something there (widening) needs
// a trusted workspace and an explicit, per-file confirmation.
package setting

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"veylo/internal/base/db"
	"veylo/internal/kit/errs"
	"veylo/internal/kit/jsonx"
)

// Kind is the value type of a setting.
type Kind string

const (
	KindString     Kind = "string"
	KindBool       Kind = "bool"
	KindInt        Kind = "int"
	KindFloat      Kind = "float"
	KindStringList Kind = "stringlist"
	KindJSON       Kind = "json"
)

// Definition declares one setting key. The module that owns the key registers
// it before the registry freezes.
type Definition struct {
	Key         string
	Kind        Kind
	Default     any
	Title       string
	Description string
	// Page groups the key into a settings page, such as "general" or
	// "appearance". Empty means "general".
	Page string
	// Group orders and titles sections within the page. Empty means the
	// page's default group.
	Group string
	// Options, when non-empty, restricts a string setting to these values.
	Options []string
	// OptionLabels localizes the display of an option without changing the
	// stored value, which is data: a missing label falls back to the value.
	OptionLabels map[string]string
	// WorkspaceOverridable allows a plain workspace value to replace the user
	// value.
	WorkspaceOverridable bool
	// Restricted marks a security-sensitive key. A workspace may only supply a
	// tighter value, and only through Tighten.
	Restricted bool
	// Tighten merges a workspace value into the current one. It reports
	// relaxed when the workspace value widens the setting; callers require
	// trust and confirmation for that. Only Restricted keys use it.
	Tighten func(current, proposed any) (next any, relaxed bool, err error)
	// Validate rejects values that are the right type but still wrong.
	Validate func(v any) error
}

// Registry holds the declared settings. Registration happens during startup;
// after Freeze the registry is read-only and safe for concurrent readers.
type Registry struct {
	mu     sync.RWMutex
	defs   map[string]Definition
	frozen bool
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{defs: map[string]Definition{}} }

// Register adds def. It rejects duplicate keys, unknown kinds and defaults of
// the wrong type.
func (r *Registry) Register(def Definition) error {
	if def.Key == "" {
		return errs.Newf(errs.ErrInvalid, "setting has no key")
	}
	if !validKind(def.Kind) {
		return errs.Newf(errs.ErrInvalid, "setting %s: unknown kind %q", def.Key, def.Kind)
	}
	if def.Restricted && def.Tighten == nil {
		return errs.Newf(errs.ErrInvalid, "setting %s: restricted keys need a Tighten function", def.Key)
	}
	if def.Default != nil {
		v, err := coerce(def, def.Default)
		if err != nil {
			return errs.E(fmt.Errorf("setting %s: %w", def.Key, err), "default")
		}
		def.Default = v
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return errs.Newf(errs.ErrConflict, "setting %s registered after freeze", def.Key)
	}
	if _, ok := r.defs[def.Key]; ok {
		return errs.Newf(errs.ErrExists, "setting %s", def.Key)
	}
	r.defs[def.Key] = def
	return nil
}

// Freeze makes the registry read-only. Later registrations are rejected.
func (r *Registry) Freeze() {
	r.mu.Lock()
	r.frozen = true
	r.mu.Unlock()
}

// Lookup returns the definition of key.
func (r *Registry) Lookup(key string) (Definition, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.defs[key]
	return d, ok
}

// DefinitionsForPage returns the definitions of one settings page in group
// order, then key order.
func (r *Registry) DefinitionsForPage(page string) []Definition {
	if page == "" {
		page = "general"
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Definition
	for _, d := range r.defs {
		p := d.Page
		if p == "" {
			p = "general"
		}
		if p == page {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// Definitions returns every definition, sorted by key.
func (r *Registry) Definitions() []Definition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Definition, 0, len(r.defs))
	for _, d := range r.defs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func validKind(k Kind) bool {
	switch k {
	case KindString, KindBool, KindInt, KindFloat, KindStringList, KindJSON:
		return true
	}
	return false
}

// coerce checks that v has the declared type (or can be converted from the
// JSON shapes a settings file produces) and returns the canonical value.
func coerce(def Definition, v any) (any, error) {
	switch def.Kind {
	case KindString:
		s, ok := v.(string)
		if !ok {
			return nil, errs.Newf(errs.ErrInvalid, "want string, have %T", v)
		}
		if len(def.Options) > 0 && !slices.Contains(def.Options, s) {
			return nil, errs.Newf(errs.ErrInvalid, "%q is not one of %v", s, def.Options)
		}
		return s, nil
	case KindBool:
		b, ok := v.(bool)
		if !ok {
			return nil, errs.Newf(errs.ErrInvalid, "want bool, have %T", v)
		}
		return b, nil
	case KindInt:
		switch n := v.(type) {
		case int:
			return n, nil
		case int64:
			return int(n), nil
		case float64:
			if n != float64(int64(n)) {
				return nil, errs.Newf(errs.ErrInvalid, "want int, have %v", n)
			}
			return int(n), nil
		}
		return nil, errs.Newf(errs.ErrInvalid, "want int, have %T", v)
	case KindFloat:
		switch n := v.(type) {
		case float64:
			return n, nil
		case int:
			return float64(n), nil
		case int64:
			return float64(n), nil
		}
		return nil, errs.Newf(errs.ErrInvalid, "want number, have %T", v)
	case KindStringList:
		switch list := v.(type) {
		case []string:
			return slices.Clone(list), nil
		case []any:
			out := make([]string, len(list))
			for i, x := range list {
				s, ok := x.(string)
				if !ok {
					return nil, errs.Newf(errs.ErrInvalid, "want []string, have %T at %d", x, i)
				}
				out[i] = s
			}
			return out, nil
		}
		return nil, errs.Newf(errs.ErrInvalid, "want []string, have %T", v)
	case KindJSON:
		if _, err := jsonx.Marshal(v); err != nil {
			return nil, errs.E(errs.ErrInvalid, "json value")
		}
		return v, nil
	}
	return nil, errs.Newf(errs.ErrInvalid, "unknown kind %q", def.Kind)
}

// Migrations returns the tables this package owns.
func Migrations() []db.Migration {
	return []db.Migration{{
		Module:  "setting",
		Version: 1,
		Name:    "settings and workspace confirmations",
		SQL: `
CREATE TABLE IF NOT EXISTS settings (
	key        TEXT PRIMARY KEY,
	value      TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS setting_workspace_confirm (
	root         TEXT PRIMARY KEY,
	hash         TEXT NOT NULL,
	confirmed_at INTEGER NOT NULL
);`,
	}}
}

// Store reads and writes settings for a registry.
type Store struct {
	reg *Registry
	db  *db.DB
}

// NewStore binds reg to the database.
func NewStore(reg *Registry, d *db.DB) *Store { return &Store{reg: reg, db: d} }

// User returns the user-scope value of key, and whether it was set.
func (s *Store) User(ctx context.Context, key string) (any, bool, error) {
	def, ok := s.reg.Lookup(key)
	if !ok {
		return nil, false, errs.Newf(errs.ErrNotFound, "setting %q", key)
	}
	raw, err := s.rawUser(ctx, key)
	if err != nil {
		return nil, false, err
	}
	if raw == "" {
		return nil, false, nil
	}
	v, err := decodeValue(def, raw)
	if err != nil {
		return nil, false, err
	}
	return v, true, nil
}

// SetUser validates and stores a user-scope value.
func (s *Store) SetUser(ctx context.Context, key string, value any) error {
	def, ok := s.reg.Lookup(key)
	if !ok {
		return errs.Newf(errs.ErrNotFound, "setting %q", key)
	}
	v, err := coerce(def, value)
	if err != nil {
		return errs.E(err, "setting %s", key)
	}
	if def.Validate != nil {
		if err := def.Validate(v); err != nil {
			return errs.E(err, "setting %s", key)
		}
	}
	b, err := jsonx.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.Write().ExecContext(ctx,
		`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, string(b), time.Now().Unix())
	return db.Classify(err)
}

// ResetUser removes the user value, restoring the default.
func (s *Store) ResetUser(ctx context.Context, key string) error {
	_, err := s.db.Write().ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	return db.Classify(err)
}

func (s *Store) rawUser(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.Read().QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", db.Classify(err)
	}
	return v, nil
}

func decodeValue(def Definition, raw string) (any, error) {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, fmt.Errorf("setting %s: %w", def.Key, err)
	}
	return coerce(def, v)
}

// Workspace describes a workspace and its trust state.
type Workspace struct {
	// Root is the workspace directory.
	Root string
	// Trusted reports whether the user trusted this workspace. Untrusted
	// workspaces contribute only tightening values.
	Trusted bool
}

// WorkspaceFile returns the path of a workspace's settings overrides.
func WorkspaceFile(root string) string {
	return filepath.Join(root, ".veylo", "settings.json")
}

// workspaceFile is the on-disk shape: a flat map of key to JSON value.
type workspaceFile map[string]json.RawMessage

// readWorkspace reads and validates the workspace file. It returns the raw
// values, the file hash (for confirmations) and warnings for ignored keys.
// A missing file is not an error.
func (s *Store) readWorkspace(ws Workspace) (workspaceFile, string, []string, error) {
	if ws.Root == "" {
		return nil, "", nil, nil
	}
	path := WorkspaceFile(ws.Root)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", nil, nil
		}
		return nil, "", nil, fmt.Errorf("setting: read %s: %w", path, err)
	}
	sum := sha256.Sum256(data)
	var file workspaceFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, "", nil, fmt.Errorf("setting: parse %s: %w", path, err)
	}
	var warnings []string
	for key := range file {
		if _, ok := s.reg.Lookup(key); !ok {
			warnings = append(warnings, "unknown key "+key)
			delete(file, key)
		}
	}
	return file, hex.EncodeToString(sum[:]), warnings, nil
}

// ConfirmWorkspace records that the user accepted the current content of the
// workspace settings file, which lets its Restricted values widen settings.
// Confirmation is per content hash: editing the file requires confirming again.
func (s *Store) ConfirmWorkspace(ctx context.Context, ws Workspace) error {
	_, hash, _, err := s.readWorkspace(ws)
	if err != nil {
		return err
	}
	if hash == "" {
		return nil
	}
	_, err = s.db.Write().ExecContext(ctx,
		`INSERT INTO setting_workspace_confirm (root, hash, confirmed_at) VALUES (?, ?, ?)
		 ON CONFLICT(root) DO UPDATE SET hash = excluded.hash, confirmed_at = excluded.confirmed_at`,
		ws.Root, hash, time.Now().Unix())
	return db.Classify(err)
}

// WorkspaceConfirmed reports whether the workspace file's current hash has
// been confirmed.
func (s *Store) WorkspaceConfirmed(ctx context.Context, ws Workspace) (bool, error) {
	_, hash, _, err := s.readWorkspace(ws)
	if err != nil || hash == "" {
		return false, err
	}
	var stored string
	err = s.db.Read().QueryRowContext(ctx,
		`SELECT hash FROM setting_workspace_confirm WHERE root = ?`, ws.Root).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, db.Classify(err)
	}
	return stored == hash, nil
}

// Effective resolves the value of key: default, then user, then workspace.
// It returns the value the UI and services should use.
func (s *Store) Effective(ctx context.Context, ws Workspace, key string) (any, error) {
	all, err := s.EffectiveAll(ctx, ws)
	if err != nil {
		return nil, err
	}
	v, ok := all[key]
	if !ok {
		return nil, errs.Newf(errs.ErrNotFound, "setting %q", key)
	}
	return v, nil
}

// Warnings are the problems found while resolving a workspace's values.
type Warnings struct {
	// Ignored lists workspace keys that were not applied, with the reason.
	Ignored []string
	// Unknown lists keys in the file that no module declared.
	Unknown []string
}

// EffectiveAll resolves every registered key. It reads the user values and the
// workspace file once.
func (s *Store) EffectiveAll(ctx context.Context, ws Workspace) (map[string]any, error) {
	out, _, err := s.Resolve(ctx, ws)
	return out, err
}

// Resolve is EffectiveAll with diagnostics.
func (s *Store) Resolve(ctx context.Context, ws Workspace) (map[string]any, Warnings, error) {
	defs := s.reg.Definitions()
	out := make(map[string]any, len(defs))
	for _, d := range defs {
		out[d.Key] = d.Default
	}
	rows, err := s.db.Read().QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, Warnings{}, db.Classify(err)
	}
	userRaw := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return nil, Warnings{}, db.Classify(err)
		}
		userRaw[k] = v
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, Warnings{}, db.Classify(err)
	}
	for k, raw := range userRaw {
		def, ok := s.reg.Lookup(k)
		if !ok {
			continue // a key removed from this build
		}
		if v, err := decodeValue(def, raw); err == nil {
			out[k] = v
		}
	}

	var warnings Warnings
	file, _, unknown, err := s.readWorkspace(ws)
	if err != nil {
		return nil, warnings, err
	}
	warnings.Unknown = unknown
	if len(file) == 0 {
		return out, warnings, nil
	}
	confirmed := false
	if ws.Trusted {
		confirmed, err = s.WorkspaceConfirmed(ctx, ws)
		if err != nil {
			return nil, warnings, err
		}
	}
	for key, raw := range file {
		def, ok := s.reg.Lookup(key)
		if !ok {
			continue
		}
		var proposed any
		if err := json.Unmarshal(raw, &proposed); err != nil {
			warnings.Ignored = append(warnings.Ignored, key+": not JSON")
			continue
		}
		v, err := coerce(def, proposed)
		if err != nil {
			warnings.Ignored = append(warnings.Ignored, key+": "+err.Error())
			continue
		}
		if def.Validate != nil {
			if err := def.Validate(v); err != nil {
				warnings.Ignored = append(warnings.Ignored, key+": "+err.Error())
				continue
			}
		}
		switch {
		case def.Restricted:
			next, relaxed, err := def.Tighten(out[key], v)
			if err != nil {
				warnings.Ignored = append(warnings.Ignored, key+": "+err.Error())
				continue
			}
			if relaxed && !(ws.Trusted && confirmed) {
				warnings.Ignored = append(warnings.Ignored, key+": workspace would widen a restricted setting")
				continue
			}
			out[key] = next
		case def.WorkspaceOverridable && ws.Trusted:
			out[key] = v
		default:
			if def.WorkspaceOverridable {
				warnings.Ignored = append(warnings.Ignored, key+": workspace is not trusted")
			} else {
				warnings.Ignored = append(warnings.Ignored, key+": not workspace overridable")
			}
		}
	}
	sort.Strings(warnings.Ignored)
	sort.Strings(warnings.Unknown)
	return out, warnings, nil
}

// String reads an effective string setting through a small typed helper.
func GetString(ctx context.Context, s *Store, ws Workspace, key string) (string, error) {
	v, err := s.Effective(ctx, ws, key)
	if err != nil {
		return "", err
	}
	str, _ := v.(string)
	return str, nil
}

// Bool reads an effective bool setting.
func GetBool(ctx context.Context, s *Store, ws Workspace, key string) (bool, error) {
	v, err := s.Effective(ctx, ws, key)
	if err != nil {
		return false, err
	}
	b, _ := v.(bool)
	return b, nil
}

// Int reads an effective int setting.
func GetInt(ctx context.Context, s *Store, ws Workspace, key string) (int, error) {
	v, err := s.Effective(ctx, ws, key)
	if err != nil {
		return 0, err
	}
	n, _ := v.(int)
	return n, nil
}
