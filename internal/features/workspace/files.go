package workspace

import (
	"bytes"
	"context"
	"os"
	"strings"

	"poietica/internal/kit/errs"
)

// Entry is one child of a directory in the tree.
type Entry struct {
	Name string
	// Path is slash-separated and relative to the workspace root.
	Path string
	Dir  bool
	Size int64
}

// Entries lists one directory. The path is relative to root; "." is the root.
// Version-control and dependency folders are hidden from the tree.
func (m *Module) Entries(ctx context.Context, root, rel string) ([]Entry, error) {
	abs, err := safeJoin(root, rel)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, errs.E(err, "workspace: stat %s", rel)
	}
	if !info.IsDir() {
		return nil, errs.Newf(errs.ErrInvalid, "%s is not a directory", rel)
	}
	dirEntries, err := os.ReadDir(abs)
	if err != nil {
		return nil, errs.E(err, "workspace: read %s", rel)
	}
	out := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if de.IsDir() && hiddenDir(name) {
			continue
		}
		entryPath := name
		if rel != "" && rel != "." {
			entryPath = strings.TrimSuffix(rel, "/") + "/" + name
		}
		var size int64
		if info, err := de.Info(); err == nil {
			size = info.Size()
		}
		out = append(out, Entry{Name: name, Path: entryPath, Dir: de.IsDir(), Size: size})
	}
	sortEntries(out)
	return out, nil
}

func hiddenDir(name string) bool {
	switch name {
	case ".git", "node_modules":
		return true
	}
	return false
}

// Preview is a file's text for the preview pane.
type Preview struct {
	Path      string
	Text      string
	Size      int64
	Lines     int
	Binary    bool
	Truncated bool
}

// PreviewLimit is the most text the preview reads.
const PreviewLimit = 256 << 10

// PreviewFile reads a file under the workspace, bounded and binary-safe.
func (m *Module) PreviewFile(ctx context.Context, root, rel string) (Preview, error) {
	abs, err := safeJoin(root, rel)
	if err != nil {
		return Preview{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return Preview{}, errs.E(err, "workspace: stat %s", rel)
	}
	if info.IsDir() {
		return Preview{}, errs.Newf(errs.ErrInvalid, "%s is a directory", rel)
	}
	f, err := os.Open(abs)
	if err != nil {
		return Preview{}, errs.E(err, "workspace: open %s", rel)
	}
	defer f.Close()
	buf := make([]byte, PreviewLimit+1)
	n, _ := f.Read(buf)
	buf = buf[:n]
	out := Preview{Path: rel, Size: info.Size(), Lines: 1}
	if bytes.IndexByte(buf[:min(len(buf), 8192)], 0) >= 0 {
		out.Binary = true
		return out, nil
	}
	if len(buf) > PreviewLimit {
		buf = buf[:PreviewLimit]
		out.Truncated = true
	}
	text := string(buf)
	out.Text = text
	out.Lines = strings.Count(text, "\n") + 1
	return out, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
