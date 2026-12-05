// Package secret keeps credentials out of the database and out of logs.
//
// A row stores only a reference, secret://<owner>/<name>. The value lives in
// the OS keychain when it is small enough (mygo.Secrets, at most 2560 bytes,
// the Windows Credential Manager's limit). Larger values are encrypted with a
// random AES-256-GCM data key that itself lives in the keychain, which is the
// pattern mygo documents for exactly this limit.
//
// When no keychain exists (Linux without a Secret Service), the store degrades
// explicitly: values stay in memory for the session by default, or go to a
// 0600 file only after the user consents, and the settings page keeps warning
// about that file. A value is never encrypted with a key stored next to it.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"poietica/internal/base/logx"
	"poietica/internal/kit/errs"
	"poietica/internal/kit/fsx"
)

// Ref names one secret. The owner is a module or provider ("openai",
// "acme.github") so that a plugin namespace cannot read another's secrets.
type Ref struct {
	Owner string
	Name  string
}

func (r Ref) String() string { return "secret://" + r.Owner + "/" + r.Name }

// Account returns the keychain account name.
func (r Ref) Account() string { return r.Owner + "/" + r.Name }

// Validate checks the shape a ref must have.
func (r Ref) Validate() error {
	if !validPart(r.Owner) || !validPart(r.Name) {
		return errs.Newf(errs.ErrInvalid, "secret ref %q", r.String())
	}
	return nil
}

func validPart(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	// One lowercase namespace segment: letters, digits, dot, underscore, dash.
	for i, c := range s {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-' {
			if i == 0 && (c == '.' || c == '_' || c == '-') {
				return false
			}
			continue
		}
		return false
	}
	return true
}

// Parse parses secret://owner/name.
func Parse(s string) (Ref, error) {
	const prefix = "secret://"
	if !strings.HasPrefix(s, prefix) {
		return Ref{}, errs.Newf(errs.ErrInvalid, "secret ref %q: want secret://owner/name", s)
	}
	rest := strings.TrimPrefix(s, prefix)
	owner, name, ok := strings.Cut(rest, "/")
	if !ok || strings.Contains(name, "/") {
		return Ref{}, errs.Newf(errs.ErrInvalid, "secret ref %q: want secret://owner/name", s)
	}
	r := Ref{Owner: owner, Name: name}
	if err := r.Validate(); err != nil {
		return Ref{}, err
	}
	return r, nil
}

// EnvName is the read-only environment override for a ref:
// secret://openai/api_key reads POIETICA_OPENAI_API_KEY.
func (r Ref) EnvName() string {
	owner := envPart(r.Owner)
	name := envPart(r.Name)
	if name == "API_KEY" {
		return "POIETICA_" + owner + "_API_KEY"
	}
	return "POIETICA_" + owner + "_" + name
}

func envPart(s string) string {
	s = strings.ToUpper(s)
	var b strings.Builder
	for _, c := range s {
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// Backend is a credential store. Get reports errs.ErrNotFound for a missing
// value and errs.ErrUnsupported when the platform has no such store.
type Backend interface {
	Name() string
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// MemoryBackend is a Backend for tests and headless runs. It never touches the
// OS keychain, which keeps unit tests from prompting for or writing real
// credentials.
type MemoryBackend struct {
	mu          sync.Mutex
	values      map[string][]byte
	Unsupported bool
}

// NewMemoryBackend returns an empty backend.
func NewMemoryBackend() *MemoryBackend {
	return &MemoryBackend{values: map[string][]byte{}}
}

// Name implements Backend.
func (m *MemoryBackend) Name() string { return "memory" }

// Get implements Backend.
func (m *MemoryBackend) Get(key string) ([]byte, error) {
	if m.Unsupported {
		return nil, errs.ErrUnsupported
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.values[key]
	if !ok {
		return nil, errs.ErrNotFound
	}
	return append([]byte(nil), v...), nil
}

// Set implements Backend.
func (m *MemoryBackend) Set(key string, value []byte) error {
	if m.Unsupported {
		return errs.ErrUnsupported
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[key] = append([]byte(nil), value...)
	return nil
}

// Delete implements Backend.
func (m *MemoryBackend) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.values, key)
	return nil
}

// Fallback is what to do without a keychain.
type Fallback uint8

const (
	// FallbackMemory keeps secrets for this run only. It is the default.
	FallbackMemory Fallback = iota
	// FallbackFile writes secrets to a 0600 file. It requires explicit
	// consent and is never silent.
	FallbackFile
)

// Mode reports where secrets are currently kept.
type Mode string

const (
	ModeKeychain  Mode = "keychain"
	ModeMemory    Mode = "memory"
	ModePlainFile Mode = "file (unencrypted)"
)

// Options configures Open.
type Options struct {
	// Service is the keychain service. Empty uses the app's identifier.
	Service string
	// Dir is the directory for encrypted large values and the plaintext
	// fallback.
	Dir string
	// Fallback applies only when the keychain is unavailable.
	Fallback Fallback
	// Keychain may be injected by tests. Nil uses mygo.Secrets.
	Keychain Backend
	// Redactor registers every value it serves, so logs can strip it.
	Redactor *logx.Redactor
}

// Store is the credential store.
type Store struct {
	backend  Backend
	dir      string
	fallback Fallback
	redactor *logx.Redactor

	mu      sync.Mutex
	memory  map[string][]byte
	dataKey []byte
	usable  bool
	probed  bool
	warning string
}

// Open returns a store. It probes the keychain once, so a Linux box without a
// Secret Service falls back immediately instead of failing on first use.
func Open(o Options) (*Store, error) {
	if o.Dir == "" {
		return nil, errs.Newf(errs.ErrInvalid, "secret store has no directory")
	}
	s := &Store{dir: o.Dir, fallback: o.Fallback, redactor: o.Redactor, memory: map[string][]byte{}}
	if o.Keychain != nil {
		s.backend = o.Keychain
	} else {
		s.backend = keychainBackend{secrets: mygo.Secrets.Service(o.Service)}
	}
	if err := s.probe(); err != nil {
		return nil, err
	}
	return s, nil
}

// probe finds out whether the keychain works by reading the data key slot (or,
// when a backend reports unsupported, by attempting a read). It never writes.
func (s *Store) probe() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.probed = true
	_, err := s.backend.Get(dataKeyAccount)
	switch {
	case err == nil:
		s.usable = true
		return nil
	case errors.Is(err, errs.ErrNotFound):
		s.usable = true
		return nil
	case errors.Is(err, errors.ErrUnsupported):
		s.usable = false
		s.setWarningLocked()
		return nil
	default:
		// An unknown failure (locked keyring, permission prompt declined) is
		// treated like an unavailable keychain; the store still works with the
		// fallback.
		s.usable = false
		s.warning = "credential store unavailable: " + err.Error()
		return nil
	}
}

func (s *Store) setWarningLocked() {
	if s.fallback == FallbackFile {
		s.warning = "no system credential store: secrets are kept in an unencrypted file with 0600 permissions"
	} else {
		s.warning = "no system credential store: secrets are kept in memory for this run only"
	}
}

// Dir returns the directory holding encrypted and fallback files.
func (s *Store) Dir() string { return s.dir }

// Mode reports the backend in use.
func (s *Store) Mode() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usable {
		return ModeKeychain
	}
	if s.fallback == FallbackFile {
		return ModePlainFile
	}
	return ModeMemory
}

// Warning explains a degraded mode, or returns "".
func (s *Store) Warning() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.warning
}

const dataKeyAccount = "poietica/data-key"

// Get returns the value of ref. It checks, in order: the environment override,
// an encrypted large-value file, the keychain, memory, and the consented
// plaintext file.
func (s *Store) Get(ref Ref) ([]byte, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	if v, ok := os.LookupEnv(ref.EnvName()); ok && v != "" {
		s.redact(string(v))
		return []byte(v), nil
	}

	if enc, err := os.ReadFile(s.encPath(ref)); err == nil {
		v, derr := s.decrypt(enc)
		if derr != nil {
			return nil, derr
		}
		s.redact(string(v))
		return v, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("secret: read %s: %w", s.encPath(ref), err)
	}

	s.mu.Lock()
	usable := s.usable
	if v, ok := s.memory[ref.Account()]; ok {
		s.mu.Unlock()
		s.redact(string(v))
		return v, nil
	}
	s.mu.Unlock()

	if usable {
		v, err := s.backend.Get(ref.Account())
		if err == nil {
			s.redact(string(v))
			return v, nil
		}
		if !errors.Is(err, errs.ErrNotFound) {
			return nil, fmt.Errorf("secret: get %s: %w", ref, err)
		}
	}

	if s.fallback == FallbackFile {
		if v, err := os.ReadFile(s.plainPath(ref)); err == nil {
			s.redact(string(v))
			return v, nil
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("secret: read %s: %w", s.plainPath(ref), err)
		}
	}
	return nil, errs.Newf(errs.ErrNotFound, "secret %s", ref)
}

// Set stores value for ref, choosing the right place for its size.
func (s *Store) Set(ref Ref, value []byte) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	if len(value) == 0 {
		return errs.Newf(errs.ErrInvalid, "secret %s: empty value", ref)
	}
	s.redact(string(value))
	s.mu.Lock()
	usable := s.usable
	s.mu.Unlock()

	if len(value) > mygo.MaxSecretSize {
		if !usable {
			if s.fallback != FallbackFile {
				return errs.Newf(errs.ErrUnsupported,
					"secret %s is %d bytes: more than a keychain keeps, and no keychain is available to hold its data key",
					ref, len(value))
			}
			return s.writePlain(ref, value)
		}
		enc, err := s.encrypt(value)
		if err != nil {
			return err
		}
		if err := fsx.EnsureDir(filepath.Dir(s.encPath(ref))); err != nil {
			return err
		}
		if err := fsx.WriteAtomic(s.encPath(ref), enc, 0o600); err != nil {
			return err
		}
		// Remove any older small value so Get cannot return stale bytes.
		_ = s.backend.Delete(ref.Account())
		return nil
	}

	if usable {
		if err := s.backend.Set(ref.Account(), value); err != nil {
			return fmt.Errorf("secret: set %s: %w", ref, err)
		}
		_ = os.Remove(s.encPath(ref))
		return nil
	}
	if s.fallback == FallbackFile {
		return s.writePlain(ref, value)
	}
	s.mu.Lock()
	s.memory[ref.Account()] = append([]byte(nil), value...)
	s.mu.Unlock()
	return nil
}

// Delete removes every copy of ref.
func (s *Store) Delete(ref Ref) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.memory, ref.Account())
	usable := s.usable
	s.mu.Unlock()
	var first error
	if usable {
		if err := s.backend.Delete(ref.Account()); err != nil && !errors.Is(err, errs.ErrNotFound) {
			first = err
		}
	}
	for _, p := range []string{s.encPath(ref), s.plainPath(ref)} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && first == nil {
			first = fmt.Errorf("secret: remove %s: %w", p, err)
		}
	}
	return first
}

// Exists reports whether any backend has a value for ref, without returning it.
func (s *Store) Exists(ref Ref) bool {
	if v, ok := os.LookupEnv(ref.EnvName()); ok && v != "" {
		return true
	}
	if _, err := os.Stat(s.encPath(ref)); err == nil {
		return true
	}
	s.mu.Lock()
	if _, ok := s.memory[ref.Account()]; ok {
		s.mu.Unlock()
		return true
	}
	s.mu.Unlock()
	if s.usable {
		if _, err := s.backend.Get(ref.Account()); err == nil {
			return true
		}
	}
	if _, err := os.Stat(s.plainPath(ref)); err == nil {
		return true
	}
	return false
}

func (s *Store) encPath(ref Ref) string {
	return filepath.Join(s.dir, "enc", ref.Owner, ref.Name+".bin")
}

func (s *Store) plainPath(ref Ref) string {
	return filepath.Join(s.dir, "plain", ref.Owner, ref.Name)
}

func (s *Store) writePlain(ref Ref, value []byte) error {
	p := s.plainPath(ref)
	if err := fsx.WriteAtomic(p, value, 0o600); err != nil {
		return err
	}
	return nil
}

// redact registers a served value with the shared redactor.
func (s *Store) redact(v string) {
	if s.redactor != nil {
		s.redactor.Add(v)
	}
}

// encrypt returns nonce||ciphertext, keyed by the data key in the keychain.
func (s *Store) encrypt(plain []byte) ([]byte, error) {
	key, err := s.loadDataKey()
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("secret: nonce: %w", err)
	}
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

func (s *Store) decrypt(blob []byte) ([]byte, error) {
	key, err := s.loadDataKey()
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(blob) < gcm.NonceSize() {
		return nil, errs.Newf(errs.ErrInvalid, "secret: truncated ciphertext")
	}
	nonce, ciphertext := blob[:gcm.NonceSize()], blob[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errs.Newf(errs.ErrInvalid, "secret: decrypt: %v", err)
	}
	return plain, nil
}

// loadDataKey reads the AES key from the keychain, creating it on first use.
func (s *Store) loadDataKey() ([]byte, error) {
	s.mu.Lock()
	if len(s.dataKey) > 0 {
		key := s.dataKey
		s.mu.Unlock()
		return key, nil
	}
	usable := s.usable
	s.mu.Unlock()
	if !usable {
		return nil, errs.Newf(errs.ErrUnsupported, "secret: no keychain for the data key")
	}
	raw, err := s.backend.Get(dataKeyAccount)
	if err == nil {
		key, derr := base64.StdEncoding.DecodeString(string(raw))
		if derr != nil || len(key) != 32 {
			return nil, errs.Newf(errs.ErrInvalid, "secret: corrupt data key")
		}
		s.mu.Lock()
		s.dataKey = key
		s.mu.Unlock()
		return key, nil
	}
	if !errors.Is(err, errs.ErrNotFound) {
		return nil, fmt.Errorf("secret: read data key: %w", err)
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("secret: generate data key: %w", err)
	}
	// Check-then-set is racy in theory; a desktop app has one store and the
	// first use happens at startup, before any other writer exists.
	if err := s.backend.Set(dataKeyAccount, []byte(base64.StdEncoding.EncodeToString(key))); err != nil {
		return nil, fmt.Errorf("secret: store data key: %w", err)
	}
	s.mu.Lock()
	s.dataKey = key
	s.mu.Unlock()
	return key, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// keychainBackend adapts mygo.Secrets.
type keychainBackend struct{ secrets mygo.SecretsModule }

func (k keychainBackend) Name() string { return "keychain" }

func (k keychainBackend) Get(key string) ([]byte, error) {
	v, err := k.secrets.Get(key)
	if err == nil {
		return v, nil
	}
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, errs.ErrNotFound
	}
	return nil, err
}

func (k keychainBackend) Set(key string, value []byte) error {
	if err := k.secrets.Set(key, value); err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			return errs.ErrUnsupported
		}
		return err
	}
	return nil
}

func (k keychainBackend) Delete(key string) error {
	if err := k.secrets.Delete(key); err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			return errs.ErrUnsupported
		}
		return err
	}
	return nil
}
