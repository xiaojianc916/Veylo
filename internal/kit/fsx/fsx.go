// Package fsx has the file helpers every module needs: creating directories,
// atomic writes and bounded reads.
package fsx

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// EnsureDir creates dir and its parents if needed.
func EnsureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("fsx: create %s: %w", dir, err)
	}
	return nil
}

// Exists reports whether path exists (of any kind).
func Exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// WriteAtomic writes data to path through a temporary file in the same
// directory and renames it into place. A crash leaves either the old file or
// the new one, never a truncated mix; readers of the path never see the
// partial write.
func WriteAtomic(path string, data []byte, perm fs.FileMode) error {
	return WriteAtomicFunc(path, perm, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// WriteAtomicFunc is WriteAtomic with the content produced by fn.
func WriteAtomicFunc(path string, perm fs.FileMode, fn func(w io.Writer) error) (err error) {
	dir := filepath.Dir(path)
	if err := EnsureDir(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("fsx: temp file for %s: %w", path, err)
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if err = fn(f); err != nil {
		return fmt.Errorf("fsx: write %s: %w", path, err)
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("fsx: sync %s: %w", path, err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("fsx: close %s: %w", path, err)
	}
	if err = os.Chmod(tmp, perm); err != nil {
		return fmt.Errorf("fsx: chmod %s: %w", tmp, err)
	}
	if err = os.Rename(tmp, path); err != nil {
		return fmt.Errorf("fsx: rename %s: %w", path, err)
	}
	return nil
}

// ReadBounded reads at most max bytes and reports whether it had to truncate.
// It never allocates more than max+1 bytes for the content.
func ReadBounded(r io.Reader, max int64) ([]byte, bool, error) {
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(b)) > max {
		return b[:max], true, nil
	}
	return b, false, nil
}

// Copy copies src to dst, creating parents, and returns the number of bytes
// written.
func Copy(dst, src string, perm fs.FileMode) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	if err := EnsureDir(filepath.Dir(dst)); err != nil {
		return 0, err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return n, err
}

// TempName returns a random name with prefix inside dir, without creating it.
// Callers that write to a fixed location use WriteAtomic instead.
func TempName(dir, prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return filepath.Join(dir, prefix+".tmp")
	}
	return filepath.Join(dir, prefix+"."+hex.EncodeToString(b[:])+".tmp")
}
