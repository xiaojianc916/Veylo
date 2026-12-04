package plugins

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Permissions a plugin may request. Anything not listed is unavailable.
const (
	PermThreadsRead   = "threads:read"
	PermThreadsCreate = "threads:create"
	PermAgentSend     = "agent:send"
	PermAgentTools    = "agent:tools"
	PermUIPanel       = "ui:panel"
	PermUICommands    = "ui:commands"
	PermStorage       = "storage"
	PermNotify        = "notify"
	PermEvents        = "events"
)

var knownPermissions = map[string]bool{
	PermThreadsRead:   true,
	PermThreadsCreate: true,
	PermAgentSend:     true,
	PermAgentTools:    true,
	PermUIPanel:       true,
	PermUICommands:    true,
	PermStorage:       true,
	PermNotify:        true,
	PermEvents:        true,
}

var manifestPermissionList = []string{
	PermThreadsRead, PermThreadsCreate, PermAgentSend, PermAgentTools,
	PermUIPanel, PermUICommands, PermStorage, PermNotify, PermEvents,
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// Manifest is plugin.json.
type Manifest struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Entry       string   `json:"entry"`
	Permissions []string `json:"permissions"`
	// Safety is the default approval class for the plugin's agent tools:
	// "read", "write" (default) or "shell".
	Safety string `json:"safety"`
}

// Validate checks the manifest and normalizes its defaults.
func (m *Manifest) Validate() error {
	m.ID = strings.TrimSpace(m.ID)
	m.Name = strings.TrimSpace(m.Name)
	m.Entry = strings.TrimSpace(m.Entry)
	if m.ID == "" {
		return fmt.Errorf("id is required")
	}
	if !idPattern.MatchString(m.ID) {
		return fmt.Errorf("id %q must be lowercase letters, digits, '.', '_' or '-'", m.ID)
	}
	if m.Name == "" {
		m.Name = m.ID
	}
	if m.Version == "" {
		m.Version = "0.1.0"
	}
	if m.Entry == "" {
		m.Entry = "main.js"
	}
	if filepath.IsAbs(m.Entry) || strings.Contains(m.Entry, "..") {
		return fmt.Errorf("entry %q must be a relative path inside the plugin", m.Entry)
	}
	if m.Safety == "" {
		m.Safety = "write"
	}
	switch m.Safety {
	case "read", "write", "shell":
	default:
		return fmt.Errorf("safety %q must be read, write or shell", m.Safety)
	}
	seen := map[string]bool{}
	for _, p := range m.Permissions {
		if !knownPermissions[p] {
			return fmt.Errorf("unknown permission %q (known: %s)", p, strings.Join(manifestPermissionList, ", "))
		}
		if seen[p] {
			return fmt.Errorf("duplicate permission %q", p)
		}
		seen[p] = true
	}
	return nil
}

// Has reports whether the plugin requested permission p.
func (m Manifest) Has(p string) bool {
	for _, x := range m.Permissions {
		if x == p {
			return true
		}
	}
	return false
}

// loadManifest reads and validates a plugin directory's plugin.json.
func loadManifest(dir string) (Manifest, error) {
	path := filepath.Join(dir, "plugin.json")
	info, err := os.Stat(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("plugin.json: %w", err)
	}
	if info.Size() > 64<<10 {
		return Manifest{}, fmt.Errorf("plugin.json is larger than 64 KB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("plugin.json: %w", err)
	}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	entry := filepath.Join(dir, m.Entry)
	if !within(dir, entry) {
		return Manifest{}, fmt.Errorf("entry %q is outside the plugin directory", m.Entry)
	}
	st, err := os.Stat(entry)
	if err != nil {
		return Manifest{}, fmt.Errorf("entry %s: %w", m.Entry, err)
	}
	if st.Size() > 2<<20 {
		return Manifest{}, fmt.Errorf("entry %s is larger than 2 MB", m.Entry)
	}
	return m, nil
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
