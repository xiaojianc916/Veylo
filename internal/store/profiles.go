package store

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"poietica/internal/domain"
)

const profileColumns = `id, name, kind, base_url, model, api_key, max_tokens, temperature,
	efforts, default_effort, created_at, updated_at`

// SettingActiveProfile is the key holding the chosen profile's ID.
const SettingActiveProfile = "active_profile_id"

func scanProfile(row interface{ Scan(...any) error }) (domain.Profile, error) {
	var p domain.Profile
	var efforts string
	var created, updated int64
	err := row.Scan(&p.ID, &p.Name, &p.Kind, &p.BaseURL, &p.Model, &p.APIKey,
		&p.MaxTokens, &p.Temperature, &efforts, &p.DefaultEffort, &created, &updated)
	if err != nil {
		return domain.Profile{}, err
	}
	if efforts != "" {
		_ = json.Unmarshal([]byte(efforts), &p.Efforts)
	}
	p.CreatedAt = fromMillis(created)
	p.UpdatedAt = fromMillis(updated)
	return p, nil
}

// effortsJSON stores the levels as the JSON array migration 5 defined.
func effortsJSON(efforts []string) string {
	if len(efforts) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(efforts)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// CreateProfile inserts p with provider defaults filled in.
func (s *Store) CreateProfile(p domain.Profile) (domain.Profile, error) {
	if !p.Kind.Valid() {
		p.Kind = domain.ProfileOpenAI
	}
	if p.ID == "" {
		p.ID = domain.NewID("pf")
	}
	if p.Name == "" {
		p.Name = p.Kind.Label()
	}
	if p.BaseURL == "" {
		p.BaseURL = p.Kind.DefaultBaseURL()
	}
	if p.Model == "" {
		p.Model = p.Kind.DefaultModel()
	}
	if p.MaxTokens <= 0 {
		p.MaxTokens = 4096
	}
	if p.Temperature == 0 {
		p.Temperature = 0.7
	}
	now := domain.Now()
	p.CreatedAt, p.UpdatedAt = now, now
	_, err := s.db.Exec(`INSERT INTO profiles (`+profileColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.Kind, p.BaseURL, p.Model, p.APIKey, p.MaxTokens, p.Temperature,
		effortsJSON(p.Efforts), p.DefaultEffort, millis(p.CreatedAt), millis(p.UpdatedAt))
	if err != nil {
		return domain.Profile{}, fmt.Errorf("create profile: %w", err)
	}
	return p, nil
}

// UpdateProfile writes every editable field of p.
func (s *Store) UpdateProfile(p domain.Profile) error {
	p.UpdatedAt = domain.Now()
	res, err := s.db.Exec(`UPDATE profiles SET name=?, kind=?, base_url=?, model=?, api_key=?,
		max_tokens=?, temperature=?, efforts=?, default_effort=?, updated_at=? WHERE id=?`,
		p.Name, p.Kind, p.BaseURL, p.Model, p.APIKey, p.MaxTokens, p.Temperature,
		effortsJSON(p.Efforts), p.DefaultEffort, millis(p.UpdatedAt), p.ID)
	if err != nil {
		return fmt.Errorf("update profile: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetProfile returns one profile.
func (s *Store) GetProfile(id string) (domain.Profile, error) {
	p, err := scanProfile(s.db.QueryRow(`SELECT `+profileColumns+` FROM profiles WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return domain.Profile{}, ErrNotFound
	}
	if err != nil {
		return domain.Profile{}, fmt.Errorf("get profile: %w", err)
	}
	return p, nil
}

// ListProfiles returns every profile, oldest first.
func (s *Store) ListProfiles() ([]domain.Profile, error) {
	rows, err := s.db.Query(`SELECT ` + profileColumns + ` FROM profiles ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("list profiles: %w", err)
	}
	defer rows.Close()
	var out []domain.Profile
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteProfile removes a profile. Threads that referred to it keep their ID;
// the caller falls back to the active profile.
func (s *Store) DeleteProfile(id string) error {
	res, err := s.db.Exec(`DELETE FROM profiles WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// EnsureDefaultProfile creates the offline demo profile when no profile
// exists, and returns it.
func (s *Store) EnsureDefaultProfile() (domain.Profile, error) {
	profiles, err := s.ListProfiles()
	if err != nil {
		return domain.Profile{}, err
	}
	if len(profiles) > 0 {
		return profiles[0], nil
	}
	p, err := s.CreateProfile(domain.Profile{
		Name:        "Demo (offline)",
		Kind:        domain.ProfileDemo,
		Model:       "poietica-demo",
		MaxTokens:   2048,
		Temperature: 0.7,
	})
	if err != nil {
		return domain.Profile{}, err
	}
	_ = s.SetSetting(SettingActiveProfile, p.ID)
	return p, nil
}

// ActiveProfile returns the selected profile, falling back to the first one
// and creating the demo profile when there is none.
func (s *Store) ActiveProfile() (domain.Profile, error) {
	if id, ok := s.GetSetting(SettingActiveProfile); ok && id != "" {
		if p, err := s.GetProfile(id); err == nil {
			return p, nil
		}
	}
	p, err := s.EnsureDefaultProfile()
	if err != nil {
		return domain.Profile{}, err
	}
	_ = s.SetSetting(SettingActiveProfile, p.ID)
	return p, nil
}

// SetActiveProfile selects a profile.
func (s *Store) SetActiveProfile(id string) error {
	if _, err := s.GetProfile(id); err != nil {
		return err
	}
	return s.SetSetting(SettingActiveProfile, id)
}
