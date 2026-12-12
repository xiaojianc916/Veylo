package platform

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

func DataDir() (string, error) {
	if dir := os.Getenv("VEYLO_DATA_DIR"); dir != "" {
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
	return filepath.Join(base, "Veylo"), nil
}

func EnsureDirs(dir string) error {
	for _, sub := range []string{"", "plugins", "logs", "artifacts", "bin"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	return nil
}

type Paths struct {
	Dir       string
	Database  string
	Plugins   string
	Artifacts string
	Bin       string
	LogFile   string
	WindowKey string
}

func PathsFor(dir string) Paths {
	return Paths{
		Dir:       dir,
		Database:  filepath.Join(dir, "veylo.db"),
		Plugins:   filepath.Join(dir, "plugins"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Bin:       filepath.Join(dir, "bin"),
		LogFile:   filepath.Join(dir, "logs", "veylo.log"),
		WindowKey: "veylo-main",
	}
}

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
