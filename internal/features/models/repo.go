package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"poietica/internal/agent/llm"
	"poietica/internal/base/db"
	"poietica/internal/kit/errs"
)

// Profiles lists every configured profile.
func (m *Module) Profiles(ctx context.Context) ([]Profile, error) {
	rows, err := m.deps.DB.Read().QueryContext(ctx,
		`SELECT id, name, family, base_url, model, context_window, max_output, temperature,
		        caps, pricing, reasoning_levels, default_reasoning, secret_ref
		 FROM model_profiles ORDER BY name`)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []Profile
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, db.Classify(err)
		}
		out = append(out, p)
	}
	return out, db.Classify(rows.Err())
}

// Profile returns one profile by ID.
func (m *Module) Profile(ctx context.Context, id string) (Profile, error) {
	row := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT id, name, family, base_url, model, context_window, max_output, temperature,
		        caps, pricing, reasoning_levels, default_reasoning, secret_ref
		 FROM model_profiles WHERE id = ?`, id)
	p, err := scanProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, errs.Newf(errs.ErrNotFound, "model profile %s", id)
	}
	return p, err
}

type scanner interface{ Scan(dest ...any) error }

func scanProfile(s scanner) (Profile, error) {
	var p Profile
	var capsJSON, pricingJSON, levelsJSON string
	if err := s.Scan(&p.ID, &p.Name, &p.Family, &p.BaseURL, &p.Model,
		&p.ContextWindow, &p.MaxOutput, &p.Temperature,
		&capsJSON, &pricingJSON, &levelsJSON, &p.DefaultReasoning, &p.SecretRef); err != nil {
		return Profile{}, err
	}
	_ = json.Unmarshal([]byte(capsJSON), &p.Caps)
	_ = json.Unmarshal([]byte(pricingJSON), &p.Pricing)
	_ = json.Unmarshal([]byte(levelsJSON), &p.ReasoningLevels)
	if len(p.ReasoningLevels) == 0 {
		p.ReasoningLevels = p.Caps.ReasoningLevels
	}
	return p, nil
}

// Save inserts or updates a profile.
func (m *Module) Save(ctx context.Context, p Profile) error {
	if p.ID == "" || p.Name == "" || p.Model == "" {
		return errs.Newf(errs.ErrInvalid, "profile needs ID, name and model")
	}
	if p.ContextWindow <= 0 {
		p.ContextWindow = 128000
	}
	if p.MaxOutput <= 0 {
		p.MaxOutput = 4096
	}
	if p.Temperature == 0 {
		p.Temperature = 0.7
	}
	caps, _ := json.Marshal(p.Caps)
	pricing, _ := json.Marshal(p.Pricing)
	levels, _ := json.Marshal(p.ReasoningLevels)
	now := time.Now().Unix()
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO model_profiles
		 (id, name, family, base_url, model, context_window, max_output, temperature,
		  caps, pricing, reasoning_levels, default_reasoning, secret_ref, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		  name = excluded.name, family = excluded.family, base_url = excluded.base_url,
		  model = excluded.model, context_window = excluded.context_window,
		  max_output = excluded.max_output, temperature = excluded.temperature,
		  caps = excluded.caps, pricing = excluded.pricing,
		  reasoning_levels = excluded.reasoning_levels,
		  default_reasoning = excluded.default_reasoning,
		  secret_ref = excluded.secret_ref, updated_at = excluded.updated_at`,
		p.ID, p.Name, p.Family, p.BaseURL, p.Model, p.ContextWindow, p.MaxOutput, p.Temperature,
		string(caps), string(pricing), string(levels), p.DefaultReasoning, p.SecretRef, now, now)
	return db.Classify(err)
}

// Delete removes a profile and its role mappings.
func (m *Module) Delete(ctx context.Context, id string) error {
	return m.deps.DB.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM model_profiles WHERE id = ?`, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM model_roles WHERE profile_id = ?`, id)
		return err
	})
}

// SetRole assigns a profile to a role.
func (m *Module) SetRole(ctx context.Context, role Role, id string) error {
	if !role.Valid() {
		return errs.Newf(errs.ErrInvalid, "unknown role %q", role)
	}
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO model_roles (role, profile_id) VALUES (?, ?)
		 ON CONFLICT(role) DO UPDATE SET profile_id = excluded.profile_id`, string(role), id)
	return db.Classify(err)
}

// Resolve returns the profile for a role.
func (m *Module) Resolve(ctx context.Context, role Role) (Profile, error) {
	var id string
	err := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT profile_id FROM model_roles WHERE role = ?`, string(role)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, errs.Newf(errs.ErrNotFound, "no profile for role %s", role)
	}
	if err != nil {
		return Profile{}, db.Classify(err)
	}
	return m.Profile(ctx, id)
}

// ActiveID returns the main role's profile ID, or "".
func (m *Module) ActiveID(ctx context.Context) (string, error) {
	var id string
	err := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT profile_id FROM model_roles WHERE role = ?`, string(RoleMain)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", db.Classify(err)
	}
	return id, nil
}

// SyncLegacy copies profiles from the pre-refactor store once, moving API keys
// into the credential store. Existing profiles are updated from the legacy row
// but their stored keys are not overwritten with empty values.
func (m *Module) SyncLegacy(ctx context.Context) error {
	if m.deps.Legacy == nil {
		return nil
	}
	active := ""
	for _, lp := range m.deps.Legacy.LegacyProfiles() {
		family := "openai-chat"
		if lp.Kind == "anthropic" {
			family = "anthropic"
		}
		p := Profile{
			ID: lp.ID, Name: lp.Name, Family: family, BaseURL: lp.BaseURL, Model: lp.Model,
			ContextWindow: 128000, MaxOutput: lp.MaxTokens, Temperature: lp.Temperature,
			ReasoningLevels: lp.Efforts, DefaultReasoning: lp.DefaultEffort,
			Caps: Caps{Tools: true, ParallelTools: true, ReasoningLevels: lp.Efforts},
		}
		if lp.APIKey != "" && m.deps.Secrets != nil {
			ref := secretRef(p.ID)
			if err := m.deps.Secrets.Set(ref, []byte(lp.APIKey)); err == nil {
				p.SecretRef = ref.String()
			}
		}
		if err := m.Save(ctx, p); err != nil {
			return err
		}
		if lp.Active {
			active = p.ID
		}
		// The old settings page keeps the key; a second sync must not lose the
		// reference we already stored.
		if p.SecretRef == "" {
			existing, err := m.Profile(ctx, p.ID)
			if err == nil && existing.SecretRef != "" {
				p.SecretRef = existing.SecretRef
				_ = m.Save(ctx, p)
			}
		}
	}
	if active != "" {
		if id, _ := m.ActiveID(ctx); id == "" {
			_ = m.SetRole(ctx, RoleMain, active)
		}
	}
	return m.Reload(ctx)
}

// Provider builds the adapter for a profile, reading its key from the
// credential store.
func (m *Module) Provider(ctx context.Context, id string) (llm.Provider, llm.ModelInfo, error) {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return nil, llm.ModelInfo{}, err
	}
	key, err := m.apiKey(p)
	if err != nil {
		return nil, llm.ModelInfo{}, err
	}
	return m.buildProvider(p, key)
}

// Roles returns the current role-to-profile mapping.
func (m *Module) Roles(ctx context.Context) (map[Role]string, error) {
	rows, err := m.deps.DB.Read().QueryContext(ctx, `SELECT role, profile_id FROM model_roles`)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	out := map[Role]string{}
	for rows.Next() {
		var role, profile string
		if err := rows.Scan(&role, &profile); err != nil {
			return nil, db.Classify(err)
		}
		out[Role(role)] = profile
	}
	return out, db.Classify(rows.Err())
}
