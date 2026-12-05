package workbuddy

import (
	"encoding/json"
	"sync"

	"poietica/internal/store"
)

// repo keeps everything under the plugin's own plugin_state namespace, the
// same isolation runtime plugins get. Accounts are one JSON array: a few
// rows, written on every mutation, and never touched by another feature.
type repo struct {
	st *store.Store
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
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, _ := r.st.PluginValue(PluginID, keyAccounts)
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
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, err := json.Marshal(accounts)
	if err != nil {
		return err
	}
	return r.st.SetPluginValue(PluginID, keyAccounts, string(raw))
}

func (r *repo) setting(key string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, _ := r.st.PluginValue(PluginID, key)
	return v
}

func (r *repo) setSetting(key, value string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = r.st.SetPluginValue(PluginID, key, value)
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
