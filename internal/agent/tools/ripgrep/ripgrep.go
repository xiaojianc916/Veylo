// Package ripgrep embeds the ripgrep build the Grep tool runs.
//
// The binary is vendored per platform by scripts/ripgrep and installed into the
// app's data directory on first use, so search never depends on the user having
// rg on PATH. Platforms without a vendored build report Available false and the
// tool stays on its Go implementation.
package ripgrep

import "errors"

// ErrUnavailable means this build has no embedded ripgrep for the platform.
var ErrUnavailable = errors.New("ripgrep: no embedded binary for this platform")

// Available reports whether this build embeds a ripgrep binary.
func Available() bool { return available }

// Path installs the embedded binary under dir, once per version, and returns
// its path. Repeated and concurrent callers converge on the same file.
func Path(dir string) (string, error) {
	if !available {
		return "", ErrUnavailable
	}
	if dir == "" {
		return "", errors.New("ripgrep: no binary directory configured")
	}
	return install(dir)
}
