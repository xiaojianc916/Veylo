// Command buildplugins builds the example plugins into drop-in packages.
//
// A Go example is compiled to wasip1 with -buildmode=c-shared, which produces a
// reactor module the host can instantiate. A manifest-only example (no
// main.go) is copied as-is. The output directory is a plugins directory: point
// Veylo's data directory at it, or copy its contents next to plugin.json under
// <data>/plugins.
//
//	go run ./scripts/buildplugins
//	go run ./scripts/buildplugins -out build/plugins
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// manifest is the subset of plugin.json this tool needs.
type manifest struct {
	ID   string `json:"id"`
	Main string `json:"main"`
}

func main() {
	out := flag.String("out", filepath.Join("build", "plugins"), "output directory")
	src := flag.String("src", filepath.Join("examples", "plugins"), "example directory")
	flag.Parse()

	built, err := Build(*src, *out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "buildplugins:", err)
		os.Exit(1)
	}
	for _, name := range built {
		fmt.Println("built", name)
	}
}

// Build compiles and copies every example into out. It returns the plugin IDs
// it wrote.
func Build(src, out string) ([]string, error) {
	// Resolve the output once: the per-example commands run with their own
	// working directory, so a relative path would land inside the example.
	abs, err := filepath.Abs(out)
	if err != nil {
		return nil, err
	}
	out = abs
	entries, err := os.ReadDir(src)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(src, entry.Name())
		data, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
		if err != nil {
			continue
		}
		var man manifest
		if err := json.Unmarshal(data, &man); err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		if man.ID == "" {
			return nil, fmt.Errorf("%s: manifest has no id", dir)
		}
		// A fresh output directory, so a removed file cannot linger.
		dest := filepath.Join(out, man.ID)
		if err := os.RemoveAll(dest); err != nil {
			return nil, err
		}
		if err := copyResources(dir, dest); err != nil {
			return nil, fmt.Errorf("%s: %w", man.ID, err)
		}
		switch {
		case fileExists(filepath.Join(dir, "Cargo.toml")):
			if err := buildRust(dir, filepath.Join(dest, man.Main), filepath.Join(out, ".cargo", man.ID)); err != nil {
				return nil, fmt.Errorf("%s: %w", man.ID, err)
			}
		case fileExists(filepath.Join(dir, "main.go")):
			if err := buildWasm(dir, filepath.Join(dest, man.Main)); err != nil {
				return nil, fmt.Errorf("%s: %w", man.ID, err)
			}
		}
		ids = append(ids, man.ID)
	}
	sort.Strings(ids)
	return ids, nil
}

func buildWasm(dir, out string) error {
	goBin, err := exec.LookPath("go")
	if err != nil {
		return err
	}
	cmd := exec.Command(goBin, "build", "-buildmode=c-shared", "-o", out, ".")
	cmd.Dir = dir
	// Each example is its own module. Build it outside the repository's
	// go.work, where -mod=mod is rejected because workspace mode owns the
	// module graph.
	cmd.Env = append(os.Environ(),
		"GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0", "GOFLAGS=-mod=mod", "GOWORK=off")
	if combined, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w\n%s", err, combined)
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// buildRust compiles one example crate for wasm32-wasip1 and copies its module
// to main. The target directory lives under the output, so a build leaves no
// artifacts in the example directory.
func buildRust(dir, main, targetDir string) error {
	cargoBin, err := exec.LookPath("cargo")
	if err != nil {
		return fmt.Errorf("cargo is not installed; run: rustup target add wasm32-wasip1")
	}
	cmd := exec.Command(cargoBin, "build", "--release", "--target", "wasm32-wasip1")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CARGO_TARGET_DIR="+targetDir)
	if combined, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w\n%s", err, combined)
	}
	built, err := filepath.Glob(filepath.Join(targetDir, "wasm32-wasip1", "release", "*.wasm"))
	if err != nil || len(built) == 0 {
		return fmt.Errorf("cargo produced no wasm module in %s", targetDir)
	}
	return copyFile(built[0], main)
}

// copyResources copies everything except sources and build leftovers, so the
// output is exactly what a plugin package ships.
func copyResources(src, dest string) error {
	hasCargo := fileExists(filepath.Join(src, "Cargo.toml"))
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dest, 0o755)
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "target" {
				return filepath.SkipDir
			}
			if name == "src" && hasCargo {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dest, rel), 0o755)
		}
		if strings.HasSuffix(name, ".go") || name == "go.mod" || name == "go.sum" ||
			name == "Cargo.toml" || name == "Cargo.lock" {
			return nil
		}
		return copyFile(path, filepath.Join(dest, rel))
	})
}

func copyFile(src, dest string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dest, data, 0o644)
}
