package logx_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poietica/internal/base/logx"
)

func TestRedactorStripsValuesAndShapes(t *testing.T) {
	r := logx.NewRedactor()
	r.Add("dummy-secret-value-42")
	cases := []struct {
		in       string
		contains string
	}{
		{"the token is dummy-secret-value-42 here", "dummy-secret-value-42"},
		{"Authorization: Bearer abcdefghijklmnopqrstuv", "abcdefghijklmnopqrstuv"},
		{"key sk-abcdefghijklmnop", "sk-abcdefghijklmnop"},
		{"aws AKIAABCDEFGHIJKLMNOP", "AKIAABCDEFGHIJKLMNOP"},
	}
	for _, c := range cases {
		out := r.Redact(c.in)
		if strings.Contains(out, c.contains) {
			t.Errorf("Redact(%q) = %q, still contains %q", c.in, out, c.contains)
		}
		if !strings.Contains(out, logx.Replacement) {
			t.Errorf("Redact(%q) = %q, no replacement marker", c.in, out)
		}
	}
	if got := r.Redact("short"); got != "short" {
		t.Errorf("Redact(short) = %q", got)
	}
}

func TestRedactorLeavesOrdinaryText(t *testing.T) {
	r := logx.NewRedactor()
	const text = "build finished in 1.2s with 0 errors"
	if got := r.Redact(text); got != text {
		t.Fatalf("Redact(%q) = %q", text, got)
	}
}

func TestLoggerWritesAndRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	logger, err := logx.Open(logx.Options{Path: path, MaxBytes: 512, Keep: 2})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	logger.Redactor.Add("dummy-secret-value-42")
	for i := 0; i < 100; i++ {
		logger.Info("line with a dummy-secret-value-42 payload", "n", i)
	}
	if err := logger.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	rotated, err := filepath.Glob(path + ".*")
	if err != nil {
		t.Fatal(err)
	}
	if len(rotated) == 0 {
		t.Fatal("log file did not rotate")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) > 4 {
		t.Fatalf("kept %d files, want at most current + 2 rotations", len(entries))
	}
	all, _ := os.ReadFile(path)
	if strings.Contains(string(all), "dummy-secret-value-42") {
		t.Fatal("current log file contains the secret")
	}
	for _, r := range rotated {
		b, _ := os.ReadFile(r)
		if strings.Contains(string(b), "dummy-secret-value-42") {
			t.Fatalf("rotated file %s contains the secret", r)
		}
	}
}

func TestOpenWithoutPathLogsToStderr(t *testing.T) {
	logger, err := logx.Open(logx.Options{Stderr: true})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	logger.Info("hello")
	if err := logger.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
