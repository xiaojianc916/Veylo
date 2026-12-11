//go:build !(windows && amd64)

package ripgrep_test

import (
	"errors"
	"testing"

	"veylo/internal/agent/tools/ripgrep"
)

func TestUnavailableWithoutAVendoredBuild(t *testing.T) {
	if ripgrep.Available() {
		t.Fatal("this platform should not report a bundled ripgrep")
	}
	if _, err := ripgrep.Path(t.TempDir()); !errors.Is(err, ripgrep.ErrUnavailable) {
		t.Fatalf("Path error = %v", err)
	}
}
