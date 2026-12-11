//go:build !(windows && amd64)

package ripgrep

// available is false here: this platform has no vendored ripgrep build, so the
// Grep tool stays on its Go implementation.
const available = false

func install(string) (string, error) { return "", ErrUnavailable }
