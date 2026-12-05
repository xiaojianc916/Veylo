// Package model resolves model roles and wraps provider streaming with the
// retry and collection helpers the runtime needs. It is the Go counterpart of
// ZCode's ModelRef / ModelRole / adapter boundary.
package model

import (
	"fmt"
	"strings"

	"poietica/internal/domain"
)

// Role is a model slot. The same provider can serve several roles with
// different models (a cheap lite model, a strong main model, etc.).
type Role string

const (
	RoleMain     Role = "main"
	RoleLite     Role = "lite"
	RoleCompact  Role = "compact"
	RoleReview   Role = "review"
	RoleSubagent Role = "subagent"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool {
	switch r {
	case RoleMain, RoleLite, RoleCompact, RoleReview, RoleSubagent:
		return true
	}
	return false
}

// SettingKey is the settings key that overrides a role's profile.
func (r Role) SettingKey() string { return "model_role." + string(r) }

// Ref is a resolved model reference.
type Ref struct {
	Role      Role   `json:"role"`
	ProfileID string `json:"profile_id"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model"`
	Source    string `json:"source,omitempty"`
}

// ProfileSource is the lookup surface the resolver needs. *store.Store
// implements it.
type ProfileSource interface {
	GetProfile(id string) (domain.Profile, error)
	ActiveProfile() (domain.Profile, error)
	GetSetting(key string) (string, bool)
}

// Resolver picks the profile for a role.
type Resolver struct{ Source ProfileSource }

// Resolve returns the profile and reference for role. Precedence:
//  1. an explicit thread profile for the main role;
//  2. model_role.<role> setting;
//  3. the active profile.
func (r Resolver) Resolve(role Role, threadProfileID string) (domain.Profile, Ref, error) {
	if !role.Valid() {
		role = RoleMain
	}
	if role == RoleMain && strings.TrimSpace(threadProfileID) != "" {
		if p, err := r.Source.GetProfile(threadProfileID); err == nil {
			return p, refFor(role, p, "thread"), nil
		}
	}
	if r.Source != nil {
		if id, ok := r.Source.GetSetting(role.SettingKey()); ok && strings.TrimSpace(id) != "" {
			if p, err := r.Source.GetProfile(strings.TrimSpace(id)); err == nil {
				return p, refFor(role, p, "setting"), nil
			}
		}
	}
	if r.Source == nil {
		return domain.Profile{}, Ref{}, fmt.Errorf("no profile source configured")
	}
	p, err := r.Source.ActiveProfile()
	if err != nil {
		return domain.Profile{}, Ref{}, fmt.Errorf("no model profile: %w", err)
	}
	return p, refFor(role, p, "active"), nil
}

func refFor(role Role, p domain.Profile, source string) Ref {
	return Ref{Role: role, ProfileID: p.ID, Provider: string(p.Kind), Model: p.Model, Source: source}
}
