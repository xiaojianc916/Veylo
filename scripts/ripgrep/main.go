// Command ripgrep vendors the ripgrep build the agent's Grep tool runs.
//
// The binary is embedded in the app (internal/agent/tools/ripgrep), so search
// never depends on the user having rg on PATH. Upgrading means bumping
// rgVersion and the archive hash in artifacts, then re-running this command:
//
//	go run ./scripts/ripgrep
//	go run ./scripts/ripgrep -src path/to/ripgrep-16.0.0-x86_64-pc-windows-msvc.zip
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"go/format"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// rgVersion is the pinned upstream release. It is the source of truth for what
// is vendored and what version_gen.go declares.
const rgVersion = "16.0.0"

// licenses are the files shipped next to the binary in the upstream archive.
var licenses = []string{"LICENSE-MIT", "UNLICENSE", "COPYING"}

// artifact is one platform build inside the pinned release. A build only embeds
// the artifact of the platform it targets, so the table can grow per platform
// without growing every binary.
type artifact struct {
	goos   string
	goarch string
	asset  string // release asset file name
	sha256 string // sha256 of that asset, checked before unpacking
}

// artifacts are the platform builds the app can embed.
var artifacts = []artifact{
	{
		goos:   "windows",
		goarch: "amd64",
		asset:  "ripgrep-16.0.0-x86_64-pc-windows-msvc.zip",
		sha256: "f418ae83e63046a94a7b5f3a44bf3a169f66e689164856ecee02547131c73931",
	},
}

func main() {
	src := flag.String("src", "", "local release archive to unpack instead of downloading")
	dir := flag.String("dir", filepath.Join("internal", "agent", "tools", "ripgrep"), "ripgrep package to write")
	platform := flag.String("platform", "", "only vendor one platform, e.g. windows/amd64")
	flag.Parse()

	selected, err := selectArtifacts(*platform)
	if err != nil {
		fail(err)
	}
	if *src != "" && len(selected) != 1 {
		fail(fmt.Errorf("-src needs -platform when more than one build is vendored"))
	}
	for _, a := range selected {
		files, err := load(rgVersion, *src, a)
		if err != nil {
			fail(err)
		}
		if err := write(*dir, rgVersion, a, files); err != nil {
			fail(err)
		}
	}
	if err := writeVersion(*dir, rgVersion); err != nil {
		fail(err)
	}
	fmt.Printf("ripgrep %s vendored into %s\n", rgVersion, *dir)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "ripgrep:", err)
	os.Exit(1)
}

// selectArtifacts picks the builds to vendor: all of them by default, or the
// one -platform names.
func selectArtifacts(platform string) ([]artifact, error) {
	if platform == "" {
		return artifacts, nil
	}
	want := strings.ReplaceAll(platform, "/", "-")
	var out []artifact
	for _, a := range artifacts {
		if a.goos+"-"+a.goarch == want {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no vendored build for %s", platform)
	}
	return out, nil
}

// load returns the upstream files an artifact needs, keyed by relative name:
// the platform binary plus the shared licenses.
func load(version, src string, a artifact) (map[string][]byte, error) {
	archive, err := readArchive(version, src, a)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != a.sha256 {
		return nil, fmt.Errorf("%s: sha256 %s does not match the pinned %s", a.asset, got, a.sha256)
	}
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	// The release archive keeps everything under a versioned directory.
	prefix := strings.TrimSuffix(strings.TrimSuffix(a.asset, ".zip"), ".tar.gz") + "/"
	want := map[string]bool{a.binaryName(): true}
	for _, name := range licenses {
		want[name] = true
	}
	out := make(map[string][]byte, len(want))
	for _, f := range zr.File {
		name := strings.TrimPrefix(f.Name, prefix)
		if !want[name] {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		out[name] = data
	}
	for name := range want {
		if out[name] == nil {
			return nil, fmt.Errorf("%s has no %s", a.asset, name)
		}
	}
	return out, nil
}

// readArchive returns the release archive bytes, from a local file or the
// pinned release URL.
func readArchive(version, src string, a artifact) ([]byte, error) {
	if src != "" {
		return os.ReadFile(src)
	}
	url := fmt.Sprintf("https://github.com/BurntSushi/ripgrep/releases/download/%s/%s", version, a.asset)
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// write lays out one platform build: bin/<goos>-<goarch>/rg[.exe], the shared
// licenses, and a VERSION record of the binary hash.
func write(dir, version string, a artifact, files map[string][]byte) error {
	platformDir := filepath.Join(dir, "bin", a.goos+"-"+a.goarch)
	if err := os.MkdirAll(platformDir, 0o755); err != nil {
		return err
	}
	binary := files[a.binaryName()]
	if err := os.WriteFile(filepath.Join(platformDir, a.binaryName()), binary, 0o644); err != nil {
		return err
	}
	if err := prune(platformDir, map[string]bool{a.binaryName(): true}); err != nil {
		return err
	}
	for _, name := range licenses {
		if err := os.WriteFile(filepath.Join(dir, name), files[name], 0o644); err != nil {
			return err
		}
	}
	sum := sha256.Sum256(binary)
	line := fmt.Sprintf("ripgrep %s %s/%s sha256=%s\n", version, a.goos, a.goarch, hex.EncodeToString(sum[:]))
	versionPath := filepath.Join(dir, "VERSION")
	// Keep the records of the other platforms; replace this one's.
	existing, _ := os.ReadFile(versionPath)
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimSpace(string(existing)), "\n") {
		if l == "" || strings.HasPrefix(l, "ripgrep "+version+" "+a.goos+"/"+a.goarch+" ") {
			continue
		}
		b.WriteString(l + "\n")
	}
	b.WriteString(line)
	return os.WriteFile(versionPath, []byte(b.String()), 0o644)
}

// writeVersion generates version_gen.go, the one place the Go package reads the
// vendored release number from.
func writeVersion(dir, version string) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by scripts/ripgrep from ripgrep %s; DO NOT EDIT.\n\n", version)
	b.WriteString("package ripgrep\n\n")
	b.WriteString("// Version is the ripgrep release embedded in the app on supported platforms.\n")
	fmt.Fprintf(&b, "const Version = %q\n", version)
	src, err := format.Source(b.Bytes())
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "version_gen.go"), src, 0o644)
}

// prune removes the files of dir that keep does not name.
func prune(dir string, keep map[string]bool) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.IsDir() || keep[f.Name()] {
			continue
		}
		if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
			return err
		}
	}
	return nil
}

// binaryName is the executable name inside the release archive.
func (a artifact) binaryName() string {
	if a.goos == "windows" {
		return "rg.exe"
	}
	return "rg"
}
