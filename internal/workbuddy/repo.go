package workbuddy

import (
	"context"
	"encoding/json"
	"sync"

	"poietica/internal/base/db"
)

// repo keeps everything in the service's own table. Accounts are one JSON
// array: a few rows, written on every mutation, and never touched by another
// feature.
type repo struct {
	db *db.DB
	mu sync.Mutex
}

const (
	keyAccounts   = "accounts"
	keyEnabled    = "proxy_enabled"
	keyAuto       = "auto_checkin"
	keyPreferred  = "preferred_account_id"
	keyRegistered = "provider_registered"
	keyProfiles   = "profile_ids"
)

func (r *repo) accounts() []Account {
	raw := r.value(keyAccounts)
	if raw == "" {
		return nil
	}
	var out []Account
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

func (r *repo) save(accounts []Account) error {
	raw, err := json.Marshal(accounts)
	if err != nil {
		return err
	}
	return r.set(keyAccounts, string(raw))
}

func (r *repo) setting(key string) string { return r.value(key) }

func (r *repo) setSetting(key, value string) {
	_ = r.set(key, value)
}

func (r *repo) value(key string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var value string
	_ = r.db.Read().QueryRowContext(context.Background(),
		`SELECT value FROM workbuddy_state WHERE key = ?`, key).Scan(&value)
	return value
}

func (r *repo) set(key, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.db.Write().ExecContext(context.Background(),
		`INSERT INTO workbuddy_state (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return db.Classify(err)
}

func (r *repo) profileIDs() []string {
	raw := r.setting(keyProfiles)
	if raw == "" {
		return nil
	}
	var out []string
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

func (r *repo) setProfileIDs(ids []string) {
	raw, _ := json.Marshal(ids)
	r.setSetting(keyProfiles, string(raw))
}
