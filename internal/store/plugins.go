package store

import (
	"time"

	"poietica/internal/domain"
)

// ListPluginRecords returns every persisted plugin enable/disable state.
func (s *Store) ListPluginRecords() (map[string]domain.PluginRecord, error) {
	rows, err := s.db.Query(`SELECT plugin_id, enabled, updated_at FROM plugin_records`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]domain.PluginRecord{}
	for rows.Next() {
		var r domain.PluginRecord
		var enabled int
		var updated int64
		if err := rows.Scan(&r.ID, &enabled, &updated); err != nil {
			return nil, err
		}
		r.Enabled = enabled != 0
		r.UpdatedAt = fromMillis(updated)
		out[r.ID] = r
	}
	return out, rows.Err()
}

// SetPluginEnabled records whether a plugin is enabled.
func (s *Store) SetPluginEnabled(id string, enabled bool) error {
	_, err := s.db.Exec(`INSERT INTO plugin_records (plugin_id, enabled, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(plugin_id) DO UPDATE SET enabled=excluded.enabled, updated_at=excluded.updated_at`,
		id, boolInt(enabled), time.Now().UnixMilli())
	return err
}

// PluginValue reads a plugin's private key.
func (s *Store) PluginValue(pluginID, key string) (string, bool) {
	var v string
	if err := s.db.QueryRow(`SELECT value FROM plugin_state WHERE plugin_id=? AND key=?`, pluginID, key).Scan(&v); err != nil {
		return "", false
	}
	return v, true
}

// SetPluginValue writes a plugin's private key.
func (s *Store) SetPluginValue(pluginID, key, value string) error {
	_, err := s.db.Exec(`INSERT INTO plugin_state (plugin_id, key, value) VALUES (?, ?, ?)
		ON CONFLICT(plugin_id, key) DO UPDATE SET value=excluded.value`, pluginID, key, value)
	return err
}

// DeletePluginValues removes every value of a plugin.
func (s *Store) DeletePluginValues(pluginID string) error {
	_, err := s.db.Exec(`DELETE FROM plugin_state WHERE plugin_id=?`, pluginID)
	return err
}
