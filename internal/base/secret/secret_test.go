package secret_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poietica/internal/base/logx"
	"poietica/internal/base/secret"
	"poietica/internal/kit/errs"
)

// fakeKeychain is an in-memory Backend.
type fakeKeychain struct {
	values      map[string][]byte
	unsupported bool
}

func newFake() *fakeKeychain { return &fakeKeychain{values: map[string][]byte{}} }

func (f *fakeKeychain) Name() string { return "fake" }

func (f *fakeKeychain) Get(key string) ([]byte, error) {
	if f.unsupported {
		return nil, errs.ErrUnsupported
	}
	v, ok := f.values[key]
	if !ok {
		return nil, errs.ErrNotFound
	}
	return append([]byte(nil), v...), nil
}

func (f *fakeKeychain) Set(key string, value []byte) error {
	if f.unsupported {
		return errs.ErrUnsupported
	}
	f.values[key] = append([]byte(nil), value...)
	return nil
}

func (f *fakeKeychain) Delete(key string) error {
	delete(f.values, key)
	return nil
}

func store(t *testing.T, backend secret.Backend, fallback secret.Fallback) (*secret.Store, *logx.Redactor) {
	t.Helper()
	red := logx.NewRedactor()
	s, err := secret.Open(secret.Options{
		Dir:      t.TempDir(),
		Fallback: fallback,
		Keychain: backend,
		Redactor: red,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s, red
}

func TestSmallValueUsesKeychain(t *testing.T) {
	backend := newFake()
	s, red := store(t, backend, secret.FallbackMemory)
	ref := secret.Ref{Owner: "openai", Name: "api_key"}
	if err := s.Set(ref, []byte("dummy-secret-value-42")); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, ok := backend.values[ref.Account()]; !ok {
		t.Fatal("value was not written to the keychain")
	}
	got, err := s.Get(ref)
	if err != nil || string(got) != "dummy-secret-value-42" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	// The value was handed to the redactor.
	if out := red.Redact("key is sk-test-0123456789abcdef"); strings.Contains(out, "dummy-secret-value-42") {
		t.Fatalf("redactor did not strip the secret: %q", out)
	}
	if !s.Exists(ref) {
		t.Fatal("Exists is false after Set")
	}
	if err := s.Delete(ref); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := s.Get(ref); !errs.Is(err, errs.ErrNotFound) {
		t.Fatalf("Get after Delete = %v", err)
	}
}

func TestLargeValueIsEncryptedNextToDataKey(t *testing.T) {
	backend := newFake()
	s, _ := store(t, backend, secret.FallbackMemory)
	ref := secret.Ref{Owner: "oauth", Name: "bundle"}
	large := bytes.Repeat([]byte("token-material-"), 400) // ~6 KB, over the keychain limit
	if err := s.Set(ref, large); err != nil {
		t.Fatalf("Set large: %v", err)
	}
	if _, ok := backend.values[ref.Account()]; ok {
		t.Fatal("large value was written to the keychain")
	}
	if _, ok := backend.values["poietica/data-key"]; !ok {
		t.Fatal("no data key was created")
	}
	got, err := s.Get(ref)
	if err != nil {
		t.Fatalf("Get large: %v", err)
	}
	if !bytes.Equal(got, large) {
		t.Fatal("large value did not round-trip")
	}
	// The file on disk must not contain the plaintext.
	var encPath string
	filepath.Walk(s.Dir(), func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			encPath = path
		}
		return nil
	})
	if encPath == "" {
		t.Fatal("no encrypted file written")
	}
	raw, _ := os.ReadFile(encPath)
	if bytes.Contains(raw, []byte("token-material")) {
		t.Fatal("encrypted file contains plaintext")
	}
}

func TestFallbackMemoryWhenNoKeychain(t *testing.T) {
	backend := newFake()
	backend.unsupported = true
	s, _ := store(t, backend, secret.FallbackMemory)
	if s.Mode() != secret.ModeMemory {
		t.Fatalf("Mode = %q, want memory", s.Mode())
	}
	if s.Warning() == "" {
		t.Fatal("no warning for degraded mode")
	}
	ref := secret.Ref{Owner: "openai", Name: "api_key"}
	if err := s.Set(ref, []byte("in-memory-only")); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := s.Get(ref)
	if err != nil || string(got) != "in-memory-only" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if !s.Exists(ref) {
		t.Fatal("Exists is false for a memory value")
	}
}

func TestFallbackFileOnlyWithConsent(t *testing.T) {
	backend := newFake()
	backend.unsupported = true
	s, _ := store(t, backend, secret.FallbackFile)
	if s.Mode() != secret.ModePlainFile {
		t.Fatalf("Mode = %q", s.Mode())
	}
	ref := secret.Ref{Owner: "openai", Name: "api_key"}
	if err := s.Set(ref, []byte("written-to-file")); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := s.Get(ref)
	if err != nil || string(got) != "written-to-file" {
		t.Fatalf("Get = %q, %v", got, err)
	}
}

func TestLargeValueWithoutKeychainFails(t *testing.T) {
	backend := newFake()
	backend.unsupported = true
	s, _ := store(t, backend, secret.FallbackMemory)
	ref := secret.Ref{Owner: "oauth", Name: "bundle"}
	err := s.Set(ref, bytes.Repeat([]byte("x"), 4000))
	if !errs.Is(err, errs.ErrUnsupported) {
		t.Fatalf("large Set without keychain = %v, want ErrUnsupported", err)
	}
}

func TestEnvOverride(t *testing.T) {
	backend := newFake()
	s, _ := store(t, backend, secret.FallbackMemory)
	ref := secret.Ref{Owner: "openai", Name: "api_key"}
	t.Setenv("POIETICA_OPENAI_API_KEY", "from-env-0123456789")
	got, err := s.Get(ref)
	if err != nil || string(got) != "from-env-0123456789" {
		t.Fatalf("Get = %q, %v", got, err)
	}
}

func TestParseRef(t *testing.T) {
	r, err := secret.Parse("secret://acme.github/token")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if r.Owner != "acme.github" || r.Name != "token" {
		t.Fatalf("ref = %+v", r)
	}
	for _, bad := range []string{"", "acme/token", "secret://", "secret:///name", "secret://owner/", "secret://owner/a/b"} {
		if _, err := secret.Parse(bad); err == nil {
			t.Errorf("Parse(%q) succeeded", bad)
		}
	}
}
