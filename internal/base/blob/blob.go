// Package blob is the content-addressed store for large values: tool output
// artifacts, file pre-images for rollback, images and attachments.
//
// The database only keeps sha256 hashes; the bytes live under the data
// directory in a two-level directory tree. A value is reachable from a session
// for as long as a blob_refs row names an owner (a session, a thread, a
// change ledger entry). GC removes files that no row references and that are
// older than a safety window, so a put that is about to be ref'd cannot be
// collected in between.
package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"poietica/internal/base/db"
	"poietica/internal/base/paths"
	"poietica/internal/kit/errs"
	"poietica/internal/kit/fsx"
)

// Ref identifies one stored value.
type Ref struct {
	Hash string // lowercase hex sha256
	Size int64
}

// Migrations returns the tables this package owns.
func Migrations() []db.Migration {
	return []db.Migration{{
		Module:  "blob",
		Version: 1,
		Name:    "blob references",
		SQL: `
CREATE TABLE IF NOT EXISTS blob_refs (
	hash       TEXT NOT NULL,
	owner      TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (hash, owner)
);
CREATE INDEX IF NOT EXISTS blob_refs_owner ON blob_refs(owner);`,
	}}
}

// Store reads and writes blobs.
type Store struct {
	layout paths.Layout
	db     *db.DB
}

// New returns a store over layout.
func New(layout paths.Layout, d *db.DB) *Store {
	return &Store{layout: layout, db: d}
}

// Put stores the content read from r and returns its hash and size. Content
// that already exists is not rewritten: the hash is the identity.
func (s *Store) Put(ctx context.Context, r io.Reader) (Ref, error) {
	if err := fsx.EnsureDir(s.layout.Blobs); err != nil {
		return Ref{}, err
	}
	tmp, err := os.CreateTemp(s.layout.Blobs, ".incoming-*")
	if err != nil {
		return Ref{}, fmt.Errorf("blob: temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		tmp.Close()
		return Ref{}, fmt.Errorf("blob: write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return Ref{}, fmt.Errorf("blob: sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return Ref{}, fmt.Errorf("blob: close: %w", err)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	dst := s.layout.BlobPath(sum)
	if _, err := os.Stat(dst); err == nil {
		return Ref{Hash: sum, Size: n}, nil // already stored
	}
	if err := fsx.EnsureDir(filepath.Dir(dst)); err != nil {
		return Ref{}, err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return Ref{}, fmt.Errorf("blob: install %s: %w", sum, err)
	}
	return Ref{Hash: sum, Size: n}, nil
}

// PutBytes is Put for a slice.
func (s *Store) PutBytes(ctx context.Context, b []byte) (Ref, error) {
	return s.Put(ctx, bytes.NewReader(b))
}

// Open returns the content of the blob with hash.
func (s *Store) Open(hash string) (io.ReadCloser, error) {
	if !validHash(hash) {
		return nil, errs.Newf(errs.ErrInvalid, "blob hash %q", hash)
	}
	f, err := os.Open(s.layout.BlobPath(hash))
	if os.IsNotExist(err) {
		return nil, errs.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return f, nil
}

// Has reports whether the bytes exist.
func (s *Store) Has(hash string) bool {
	if !validHash(hash) {
		return false
	}
	_, err := os.Stat(s.layout.BlobPath(hash))
	return err == nil
}

// Ref records that owner depends on hash. Ref is idempotent.
func (s *Store) Ref(ctx context.Context, hash, owner string) error {
	if !validHash(hash) {
		return errs.Newf(errs.ErrInvalid, "blob hash %q", hash)
	}
	_, err := s.db.Write().ExecContext(ctx,
		`INSERT INTO blob_refs (hash, owner, created_at) VALUES (?, ?, ?)
		 ON CONFLICT(hash, owner) DO NOTHING`,
		hash, owner, time.Now().Unix())
	return db.Classify(err)
}

// Unref drops one reference. Other owners keep the bytes alive.
func (s *Store) Unref(ctx context.Context, hash, owner string) error {
	_, err := s.db.Write().ExecContext(ctx, `DELETE FROM blob_refs WHERE hash = ? AND owner = ?`, hash, owner)
	return db.Classify(err)
}

// UnrefOwner drops every reference held by owner, for deleting a session or a
// thread.
func (s *Store) UnrefOwner(ctx context.Context, owner string) error {
	_, err := s.db.Write().ExecContext(ctx, `DELETE FROM blob_refs WHERE owner = ?`, owner)
	return db.Classify(err)
}

// Refs lists the owners of hash.
func (s *Store) Refs(ctx context.Context, hash string) ([]string, error) {
	rows, err := s.db.Read().QueryContext(ctx, `SELECT owner FROM blob_refs WHERE hash = ? ORDER BY owner`, hash)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			return nil, db.Classify(err)
		}
		out = append(out, o)
	}
	return out, db.Classify(rows.Err())
}

// GCStats reports what a collection pass removed.
type GCStats struct {
	Blobs int64
	Bytes int64
}

// GC removes blob files with no references that are at least olderThan old.
// It is meant for idle time, never on the UI thread.
func (s *Store) GC(ctx context.Context, olderThan time.Time) (GCStats, error) {
	var stats GCStats
	entries, err := os.ReadDir(s.layout.Blobs)
	if err != nil {
		if os.IsNotExist(err) {
			return stats, nil
		}
		return stats, err
	}
	for _, level := range entries {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		if !level.IsDir() || len(level.Name()) != 2 {
			continue
		}
		dir := filepath.Join(s.layout.Blobs, level.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			return stats, err
		}
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			hash := level.Name() + f.Name()
			if !validHash(hash) {
				continue
			}
			info, err := f.Info()
			if err != nil || info.ModTime().After(olderThan) {
				continue
			}
			refs, err := s.Refs(ctx, hash)
			if err != nil {
				return stats, err
			}
			if len(refs) > 0 {
				continue
			}
			if err := os.Remove(filepath.Join(dir, f.Name())); err != nil && !os.IsNotExist(err) {
				return stats, err
			}
			stats.Blobs++
			stats.Bytes += info.Size()
		}
	}
	return stats, nil
}

// validHash reports whether h looks like a sha256 in lowercase hex.
func validHash(h string) bool {
	if len(h) != 64 {
		return false
	}
	for _, c := range h {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
