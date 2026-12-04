// Package platform locates the app's private data and sets up logging.
package platform

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// DataDir returns Poietica's private data directory. Set POIETICA_DATA_DIR
// to isolate a development or test instance.
func DataDir() (string, error) {
	if dir := os.Getenv("POIETICA_DATA_DIR"); dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		return abs, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find user config directory: %w", err)
	}
	return filepath.Join(base, "Poietica"), nil
}

// EnsureDirs creates the data directory and its subdirectories.
func EnsureDirs(dir string) error {
	for _, sub := range []string{"", "plugins", "logs", "artifacts"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// Paths are the files Poietica owns.
type Paths struct {
	Dir       string
	Database  string
	Plugins   string
	Artifacts string
	LogFile   string
	WindowKey string
}

// PathsFor derives the app's paths from a data directory.
func PathsFor(dir string) Paths {
	return Paths{
		Dir:       dir,
		Database:  filepath.Join(dir, "poietica.db"),
		Plugins:   filepath.Join(dir, "plugins"),
		Artifacts: filepath.Join(dir, "artifacts"),
		LogFile:   filepath.Join(dir, "logs", "poietica.log"),
		WindowKey: "poietica-main",
	}
}

// NewLogger logs to stderr and to the data directory's log file.
func NewLogger(path string) (*slog.Logger, func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, func() {}, err
	}
	w := io.MultiWriter(os.Stderr, f)
	h := slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})
	logger := slog.New(h)
	return logger, func() { _ = f.Close() }, nil
}
