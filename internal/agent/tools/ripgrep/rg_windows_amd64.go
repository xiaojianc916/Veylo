//go:build windows && amd64

package ripgrep

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
)

// content holds the vendored release binary. scripts/ripgrep writes it; the
// embedded copy is the only source of truth at run time.
//
//go:embed bin/windows-amd64/rg.exe
var content embed.FS

const (
	available = true
	embedded  = "bin/windows-amd64/rg.exe"
	// binaryName is versioned so an upgrade never overwrites a file another
	// process (or an antivirus scanner) may still have open.
	binaryName = "rg-" + Version + ".exe"
)

// install writes the embedded binary to dir unless a complete copy is already
// there. The write goes through a temporary file so a crash mid-copy cannot
// leave a truncated rg.exe behind.
func install(dir string) (string, error) {
	data, err := content.ReadFile(embedded)
	if err != nil {
		return "", fmt.Errorf("ripgrep: embedded binary: %w", err)
	}
	target := filepath.Join(dir, binaryName)
	if info, err := os.Stat(target); err == nil && info.Size() == int64(len(data)) {
		return target, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("ripgrep: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "rg-*.tmp")
	if err != nil {
		return "", fmt.Errorf("ripgrep: %w", err)
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return "", fmt.Errorf("ripgrep: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return "", fmt.Errorf("ripgrep: %w", err)
	}
	if err := os.Rename(name, target); err != nil {
		os.Remove(name)
		// A concurrent process may have installed the same version first.
		if info, statErr := os.Stat(target); statErr == nil && info.Size() == int64(len(data)) {
			return target, nil
		}
		return "", fmt.Errorf("ripgrep: install binary: %w", err)
	}
	return target, nil
}
