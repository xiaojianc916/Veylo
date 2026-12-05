package hooks

import (
	"sync"
	"time"
)

// TrustRecord is the trust decision for one workspace hook source.
type TrustRecord struct {
	Path      string    `json:"path"`
	Hash      string    `json:"hash,omitempty"`
	Source    string    `json:"source,omitempty"`
	Trusted   bool      `json:"trusted"`
	DecidedAt time.Time `json:"decided_at"`
}

// TrustStore persists trust decisions.
type TrustStore interface {
	Get(path string) (TrustRecord, bool)
	Put(TrustRecord) error
	Delete(path string) error
}

// MemoryTrustStore is an in-memory trust store. The desktop app persists
// trust decisions in its own settings; this is the default for tests.
type MemoryTrustStore struct {
	mu      sync.Mutex
	records map[string]TrustRecord
}

// NewMemoryTrustStore returns an empty store.
func NewMemoryTrustStore() *MemoryTrustStore {
	return &MemoryTrustStore{records: map[string]TrustRecord{}}
}

// Get implements TrustStore.
func (s *MemoryTrustStore) Get(path string) (TrustRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[path]
	return r, ok
}

// Put implements TrustStore.
func (s *MemoryTrustStore) Put(r TrustRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.DecidedAt.IsZero() {
		r.DecidedAt = time.Now()
	}
	s.records[r.Path] = r
	return nil
}

// Delete implements TrustStore.
func (s *MemoryTrustStore) Delete(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.records, path)
	return nil
}

// TrustManager gates workspace-provided hooks. A hook file that changed since
// it was trusted must be reviewed again; this is the "trust on first use,
// re-trust on change" policy ZCode uses for workspace hooks.
type TrustManager struct {
	store TrustStore
}

// NewTrustManager wraps a store.
func NewTrustManager(store TrustStore) *TrustManager {
	if store == nil {
		store = NewMemoryTrustStore()
	}
	return &TrustManager{store: store}
}

// Evaluate reports whether a workspace hook may run. An empty path is trusted
// (built-in hooks); a changed hash invalidates a previous trust decision.
func (m *TrustManager) Evaluate(path, hash string) (bool, string) {
	if path == "" {
		return true, "built-in"
	}
	rec, ok := m.store.Get(path)
	if !ok {
		return false, "workspace hook has not been trusted"
	}
	if !rec.Trusted {
		return false, "workspace hook was rejected"
	}
	if rec.Hash != "" && hash != "" && rec.Hash != hash {
		return false, "workspace hook changed since it was trusted"
	}
	return true, "trusted"
}

// Trust records a positive decision.
func (m *TrustManager) Trust(path, hash, source string) error {
	return m.store.Put(TrustRecord{Path: path, Hash: hash, Source: source, Trusted: true})
}

// Reject records a negative decision.
func (m *TrustManager) Reject(path, hash, source string) error {
	return m.store.Put(TrustRecord{Path: path, Hash: hash, Source: source, Trusted: false})
}

// Revoke removes a decision.
func (m *TrustManager) Revoke(path string) error { return m.store.Delete(path) }
