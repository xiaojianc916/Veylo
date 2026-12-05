package app

import (
	"fmt"
	"strings"

	"poietica/internal/base/paths"
	"poietica/internal/base/secret"
	"poietica/internal/domain"
)

// layoutPaths is the data-directory layout for this app instance.
func layoutPaths(dataDir string) paths.Layout { return paths.New(dataDir) }

// profileSecretRef is the secret reference for a model profile's API key.
// Profiles are rows, so the row ID is the name under the shared "provider"
// owner.
func profileSecretRef(profileID string) secret.Ref {
	return secret.Ref{Owner: "provider", Name: profileID}
}

// syncProfileSecrets moves any plaintext API key still in the profiles table
// into the credential store and clears the column. It runs at startup, after
// the store is open and before the engine can make a request.
//
// The migration is idempotent: an empty column is left alone, and storing the
// same key twice just overwrites it.
func (a *App) syncProfileSecrets() {
	profiles, err := a.store.ListProfiles()
	if err != nil {
		a.logger.Warn("list profiles for key migration", "err", err)
		return
	}
	for _, p := range profiles {
		key := strings.TrimSpace(p.APIKey)
		if key == "" {
			continue
		}
		if err := a.secrets.Set(profileSecretRef(p.ID), []byte(key)); err != nil {
			a.logger.Warn("move API key to credential store", "profile", p.ID, "err", err)
			continue
		}
		clear := p
		clear.APIKey = ""
		if err := a.store.UpdateProfile(clear); err != nil {
			a.logger.Warn("clear plaintext API key", "profile", p.ID, "err", err)
			continue
		}
	}
	// Reload so the UI sees rows without keys, and the in-memory copies get
	// their keys from the credential store.
	a.ReloadProfiles()
}

// secretForProfile returns the API key of a profile: the credential store
// first, then the profile row (a key the user has not migrated yet). The empty
// string means "no key", which providers report as a configuration error.
func (a *App) secretForProfile(profileID string) string {
	if profileID == "" || a.secrets == nil {
		return ""
	}
	if v, err := a.secrets.Get(profileSecretRef(profileID)); err == nil {
		return string(v)
	}
	return ""
}

// storeProfileKey writes a key entered in the settings form. The database only
// ever holds an empty string.
func (a *App) storeProfileKey(profileID, key string) error {
	if profileID == "" {
		return fmt.Errorf("profile has no id")
	}
	if key == "" {
		return nil
	}
	return a.secrets.Set(profileSecretRef(profileID), []byte(key))
}

// hydrateProfile fills a profile's API key from the credential store without
// writing it back to the database.
func (a *App) hydrateProfile(p domain.Profile) domain.Profile {
	if p.APIKey == "" {
		p.APIKey = a.secretForProfile(p.ID)
	}
	return p
}
