// Command lucide vendors the Lucide icons the UI uses.
//
// It copies the upstream SVGs byte for byte from lucide-static, derives the
// filled variants the UI needs (Lucide ships outlines only), and generates
// the typed name table. Re-running it is how the icon set upgrades: the
// version flag is the only thing that changes between releases.
//
//	go run ./scripts/lucide
//	go run ./scripts/lucide -v 1.89.0
//	go run ./scripts/lucide -src path/to/unpacked/lucide-static
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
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

// lucideVersion is the pinned upstream release. It is the source of truth for
// what is vendored: lucide/VERSION is written from it.
const lucideVersion = "1.88.0"

// entry is one icon of the UI.
type entry struct {
	name   string // the UI's name; the Go constant is its CamelCase form
	slug   string // the lucide-static icon, without .svg
	derive bool   // write a filled variant of slug instead of copying it
}

// entries are the icons in declaration order. Only these are vendored.
var entries = []entry{
	{"plus", "plus", false},
	{"search", "search", false},
	{"settings", "settings", false},
	{"plugins", "blocks", false},
	{"chart", "chart-column", false},
	{"folder", "folder", false},
	{"refresh", "refresh-cw", false},
	{"send", "send", false},
	{"stop", "square", true},
	{"trash", "trash", false},
	{"pin", "pin", false},
	{"archive", "archive", false},
	{"fork", "git-fork", false},
	{"copy", "copy", false},
	{"check", "check", false},
	{"x", "x", false},
	{"close", "x", false},
	{"minimize", "minus", false},
	{"maximize", "square", false},
	{"sidebar", "panel-left", false},
	{"panel-right", "panel-right", false},
	{"maximize2", "maximize-2", false},
	{"minimize2", "minimize-2", false},
	{"globe", "globe", false},
	{"git-diff", "git-compare", false},
	{"list-collapse", "list-collapse", false},
	{"crosshair", "crosshair", false},
	{"message-square", "message-square", false},
	{"chevron-right", "chevron-right", false},
	{"chevron-left", "chevron-left", false},
	{"circle", "circle", false},
	{"plus-square", "square-plus", false},
	{"laptop", "laptop", false},
	{"laptop-minimal", "laptop-minimal", false},
	{"brain", "brain", false},
	{"wand", "wand-sparkles", false},
	{"package", "package", false},
	{"plug", "plug", false},
	{"monitor", "monitor", false},
	{"component", "component", false},
	{"cpu", "cpu", false},
	{"compose", "square-pen", false},
	{"hand", "hand", false},
	{"shield-check", "shield-check", false},
	{"shield-alert", "shield-alert", false},
	{"shield", "shield", false},
	{"up", "arrow-up", false},
	{"down", "arrow-down", false},
	{"filter", "filter", false},
	{"more", "ellipsis", false},
	{"terminal", "terminal", false},
	{"square-terminal", "square-terminal", false},
	{"wrench", "wrench", false},
	{"notepad-text", "notepad-text", false},
	{"help", "circle-help", false},
	{"message", "message-square", false},
	{"sparkles", "sparkles", false},
	{"chevron", "chevron-down", false},
	{"arrow", "arrow-right", false},
	{"clock", "clock", false},
	{"warning", "triangle-alert", false},
	{"pencil", "pencil", false},
	{"file", "file", false},
	{"play", "play", true},
	{"git", "git-branch", false},
	{"external", "external-link", false},
	{"star", "star", false},
	{"star-filled", "star", true},
	{"log-in", "log-in", false},
	{"calendar-check", "calendar-check", false},
	{"paperclip", "paperclip", false},
	{"slash", "slash", false},
	{"at-sign", "at-sign", false},
	{"sun", "sun", false},
	{"info", "info", false},
	{"hard-drive", "hard-drive", false},
	{"zap", "zap", false},
}

func main() {
	version := flag.String("v", lucideVersion, "lucide-static version to vendor")
	src := flag.String("src", "", "unpacked lucide-static package to read instead of downloading")
	dir := flag.String("dir", "internal/ui/icon", "icon package to write")
	flag.Parse()

	upstream, err := load(*version, *src)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lucide:", err)
		os.Exit(1)
	}
	if err := write(*dir, *version, upstream); err != nil {
		fmt.Fprintln(os.Stderr, "lucide:", err)
		os.Exit(1)
	}
}

// load returns the upstream files the entries need, keyed by their path in
// the package: icons/<slug>.svg and LICENSE.
func load(version, src string) (map[string][]byte, error) {
	want := map[string]bool{"LICENSE": true}
	for _, e := range entries {
		want["icons/"+e.slug+".svg"] = true
	}
	if src != "" {
		out := make(map[string][]byte, len(want))
		for name := range want {
			data, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(name)))
			if err != nil {
				return nil, err
			}
			out[name] = data
		}
		return out, nil
	}
	return download(version, want)
}

// download fetches lucide-static from the npm registry and keeps the wanted
// files, without unpacking the archive to disk.
func download(version string, want map[string]bool) (map[string][]byte, error) {
	url := fmt.Sprintf("https://registry.npmjs.org/lucide-static/-/lucide-static-%s.tgz", version)
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	out := make(map[string][]byte, len(want))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimPrefix(h.Name, "package/")
		if !want[name] {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		out[name] = data
	}
	for name := range want {
		if out[name] == nil {
			return nil, fmt.Errorf("lucide-static %s has no %s", version, name)
		}
	}
	return out, nil
}

// write lays out the icon package: vendored SVGs, derived variants, the
// license and version, then the generated name table.
func write(dir, version string, upstream map[string][]byte) error {
	lucideDir := filepath.Join(dir, "lucide")
	derivedDir := filepath.Join(dir, "lucide-derived")
	if err := os.MkdirAll(lucideDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(derivedDir, 0o755); err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, e := range entries {
		if e.derive {
			continue
		}
		name := e.slug + ".svg"
		if err := os.WriteFile(filepath.Join(lucideDir, name), upstream["icons/"+name], 0o644); err != nil {
			return err
		}
		keep[name] = true
	}
	if err := os.WriteFile(filepath.Join(lucideDir, "LICENSE"), upstream["LICENSE"], 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(lucideDir, "VERSION"), []byte("lucide-static "+version+"\n"), 0o644); err != nil {
		return err
	}
	keep["LICENSE"] = true
	keep["VERSION"] = true
	if err := prune(lucideDir, keep); err != nil {
		return err
	}

	derived := map[string]bool{}
	for _, e := range entries {
		if !e.derive {
			continue
		}
		svg := filled(e.slug, upstream["icons/"+e.slug+".svg"])
		if err := os.WriteFile(filepath.Join(derivedDir, e.name+".svg"), svg, 0o644); err != nil {
			return err
		}
		derived[e.name+".svg"] = true
	}
	if err := prune(derivedDir, derived); err != nil {
		return err
	}
	return writeNames(filepath.Join(dir, "names_gen.go"), version)
}

// filled turns an outline into a solid one: the shapes take the current
// color and the stroke goes away, which is what the UI's play, stop and
// starred states looked like before.
func filled(slug string, upstream []byte) []byte {
	s := string(upstream)
	s = strings.Replace(s, `stroke="currentColor"`, `stroke="none"`, 1)
	for _, tag := range []string{"path", "rect", "circle", "ellipse", "line", "polyline", "polygon"} {
		s = strings.ReplaceAll(s, "<"+tag, "<"+tag+` fill="currentColor"`)
	}
	head := fmt.Sprintf("<!-- lucide-derived: solid variant of %s.svg -->\n", slug)
	return []byte(head + s)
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

// writeNames generates names_gen.go: the typed names, where each icon comes
// from, and the declaration order.
func writeNames(path, version string) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by scripts/lucide from lucide-static %s; DO NOT EDIT.\n\n", version)
	b.WriteString("package icon\n\n")
	b.WriteString("// Names, in declaration order.\nconst (\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "\t%s Name = %q\n", ident(e.name), e.name)
	}
	b.WriteString(")\n\n")
	b.WriteString("// assets maps each name to the file it is parsed from: lucide/ holds the\n")
	b.WriteString("// upstream SVG, lucide-derived/ the solid variants of it.\nvar assets = map[Name]string{\n")
	for _, e := range entries {
		dir, file := "lucide", e.slug+".svg"
		if e.derive {
			dir, file = "lucide-derived", e.name+".svg"
		}
		fmt.Fprintf(&b, "\t%s: \"%s/%s\",\n", ident(e.name), dir, file)
	}
	b.WriteString("}\n\n")
	b.WriteString("// order is the declaration order Names returns.\nvar order = []Name{\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "\t%s,\n", ident(e.name))
	}
	b.WriteString("}\n")

	src, err := format.Source(b.Bytes())
	if err != nil {
		return err
	}
	return os.WriteFile(path, src, 0o644)
}

// ident is the Go identifier of an icon name: "calendar-check" is
// CalendarCheck, "log-in" LogIn, "maximize2" Maximize2.
func ident(name string) string {
	var b strings.Builder
	for _, part := range strings.Split(name, "-") {
		if part == "" {
			continue
		}
		b.WriteString(strings.ToUpper(part[:1]))
		b.WriteString(part[1:])
	}
	return b.String()
}
