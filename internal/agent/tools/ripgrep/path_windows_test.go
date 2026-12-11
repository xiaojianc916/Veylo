//go:build windows && amd64

package ripgrep_test

import (
	"os"
	"testing"

	"veylo/internal/agent/tools/ripgrep"
)

func TestPathInstallsOncePerVersion(t *testing.T) {
	dir := t.TempDir()
	first, err := ripgrep.Path(dir)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() < 1<<20 {
		t.Fatalf("binary looks truncated: %d bytes", info.Size())
	}
	second, err := ripgrep.Path(dir)
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatalf("reinstall changed the path: %q vs %q", first, second)
	}
}

func TestPathRepairsATruncatedBinary(t *testing.T) {
	dir := t.TempDir()
	path, err := ripgrep.Path(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 1); err != nil {
		t.Fatal(err)
	}
	repaired, err := ripgrep.Path(dir)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(repaired)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() < 1<<20 {
		t.Fatalf("binary was not repaired: %d bytes", info.Size())
	}
}
