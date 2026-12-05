// Package logx configures structured logging and redaction.
//
// Logs rotate by size and pass through a Redactor, which replaces credential
// values and common token shapes. The same Redactor is used for event payloads
// and subprocess environments (see base/secret and base/proc), so a secret that
// must not reach a log cannot reach it through another door either.
package logx

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Redactor replaces known secret values and token-shaped substrings.
//
// It is safe for concurrent use. Add registers a value; Redact is cheap enough
// to call on every log line and event payload.
type Redactor struct {
	mu       sync.RWMutex
	secrets  []string
	patterns []*regexp.Regexp
	// min is the shortest registered secret that will be replaced. Very short
	// values (say a 3-character token) would mangle unrelated text.
	min int
}

// NewRedactor returns an empty redactor with the token-shape patterns
// installed. The patterns live on the value, not in package state.
func NewRedactor() *Redactor {
	return &Redactor{min: 8, patterns: tokenPatterns()}
}

// tokenPatterns matches credentials that are recognisable without knowing
// their value.
func tokenPatterns() []*regexp.Regexp {
	return []*regexp.Regexp{
		regexp.MustCompile(`sk-[A-Za-z0-9_-]{12,}`),
		regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._~+/=-]{12,}`),
		regexp.MustCompile(`(?i)x-api-key[\"'\s:=]+[A-Za-z0-9._~+/=-]{12,}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	}
}

// Replacement is what Redact substitutes for a matched secret.
const Replacement = "[redacted]"

// Add registers a literal secret value. Values shorter than eight bytes are
// ignored because replacing them would corrupt ordinary text; callers that
// hold short secrets should keep them out of logs themselves.
func (r *Redactor) Add(secret string) {
	if len(secret) < r.min {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.secrets {
		if s == secret {
			return
		}
	}
	r.secrets = append(r.secrets, secret)
}

// Redact returns s with recognised secrets replaced.
func (r *Redactor) Redact(s string) string {
	if s == "" {
		return s
	}
	for _, p := range r.patterns {
		s = p.ReplaceAllString(s, Replacement)
	}
	r.mu.RLock()
	if len(r.secrets) == 0 {
		r.mu.RUnlock()
		return s
	}
	secrets := append([]string(nil), r.secrets...)
	r.mu.RUnlock()
	for _, secret := range secrets {
		s = strings.ReplaceAll(s, secret, Replacement)
	}
	return s
}

// Options configures Open.
type Options struct {
	// Path is the log file. Empty logs to stderr only.
	Path string
	// Level is the minimum level. Nil means Info.
	Level slog.Leveler
	// MaxBytes is the size at which the current file is rotated. Zero means
	// 8 MiB.
	MaxBytes int64
	// Keep is the number of rotated files kept. Zero means 3.
	Keep int
	// Stderr mirrors the log to stderr, which helps under `go run`.
	Stderr bool
	// Redactor is shared with the rest of the app. Nil creates one.
	Redactor *Redactor
}

// Logger is the app's logger and the resources that back it.
type Logger struct {
	*slog.Logger
	Redactor *Redactor
	closer   io.Closer
}

// Close flushes and closes the log file, if any.
func (l *Logger) Close() error {
	if l.closer == nil {
		return nil
	}
	return l.closer.Close()
}

// Open creates the logger described by opts.
func Open(opts Options) (*Logger, error) {
	level := opts.Level
	if level == nil {
		level = slog.LevelInfo
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	keep := opts.Keep
	if keep <= 0 {
		keep = 3
	}
	red := opts.Redactor
	if red == nil {
		red = NewRedactor()
	}

	var w io.Writer = io.Discard
	var closer io.Closer
	if opts.Path != "" {
		rw, err := newRotatingWriter(opts.Path, maxBytes, keep)
		if err != nil {
			return nil, err
		}
		w = rw
		closer = rw
	}
	if opts.Stderr {
		w = io.MultiWriter(os.Stderr, w)
	}

	base := slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})
	l := slog.New(&redactHandler{inner: base, red: red})
	return &Logger{Logger: l, Redactor: red, closer: closer}, nil
}

// redactHandler rewrites messages and attributes before delegating.
type redactHandler struct {
	inner slog.Handler
	red   *Redactor
}

func (h *redactHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.inner.Enabled(ctx, l)
}

func (h *redactHandler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, h.red.Redact(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(redactAttr(h.red, a))
		return true
	})
	return h.inner.Handle(ctx, out)
}

func (h *redactHandler) WithAttrs(as []slog.Attr) slog.Handler {
	out := make([]slog.Attr, len(as))
	for i, a := range as {
		out[i] = redactAttr(h.red, a)
	}
	return &redactHandler{inner: h.inner.WithAttrs(out), red: h.red}
}

func (h *redactHandler) WithGroup(name string) slog.Handler {
	return &redactHandler{inner: h.inner.WithGroup(name), red: h.red}
}

func redactAttr(red *Redactor, a slog.Attr) slog.Attr {
	switch a.Value.Kind() {
	case slog.KindString:
		return slog.String(a.Key, red.Redact(a.Value.String()))
	case slog.KindGroup:
		group := a.Value.Group()
		out := make([]any, len(group))
		for i, g := range group {
			out[i] = redactAttr(red, g)
		}
		return slog.Group(a.Key, out...)
	default:
		return a
	}
}

// rotatingWriter appends to one file and rotates by size. Writes are
// serialised so a rotation cannot interleave with a concurrent line.
type rotatingWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	keep     int
	f        *os.File
	size     int64
}

func newRotatingWriter(path string, maxBytes int64, keep int) (*rotatingWriter, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("logx: create log directory: %w", err)
	}
	w := &rotatingWriter{path: path, maxBytes: maxBytes, keep: keep}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *rotatingWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("logx: open %s: %w", w.path, err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return fmt.Errorf("logx: stat %s: %w", w.path, err)
	}
	w.f = f
	w.size = info.Size()
	return nil
}

// Write implements io.Writer.
func (w *rotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

// Close implements io.Closer.
func (w *rotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// rotate renames path → path.1 → path.2 … and reopens a fresh file.
func (w *rotatingWriter) rotate() error {
	if err := w.f.Close(); err != nil {
		return fmt.Errorf("logx: close for rotation: %w", err)
	}
	w.f = nil
	for i := w.keep - 1; i >= 1; i-- {
		from := rotated(w.path, i)
		to := rotated(w.path, i+1)
		_ = os.Remove(to)
		if err := os.Rename(from, to); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("logx: rotate %s: %w", from, err)
		}
	}
	if w.keep > 0 {
		_ = os.Remove(rotated(w.path, 1))
		if err := os.Rename(w.path, rotated(w.path, 1)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("logx: rotate %s: %w", w.path, err)
		}
	} else {
		_ = os.Remove(w.path)
	}
	return w.open()
}

func rotated(path string, n int) string {
	return fmt.Sprintf("%s.%d", path, n)
}
