package blob_test

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poietica/internal/base/blob"
	"poietica/internal/base/db"
	"poietica/internal/base/paths"
)

func setup(t *testing.T) (*blob.Store, *db.Handle, paths.Layout) {
	t.Helper()
	dir := t.TempDir()
	layout := paths.New(dir)
	if err := layout.Ensure(); err != nil {
		t.Fatalf("ensure layout: %v", err)
	}
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path:       layout.DB,
		Migrations: blob.Migrations(),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	return blob.New(layout, h.DB), h, layout
}

func TestPutGetRoundTrip(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	content := "hello artifact"
	ref, err := s.Put(ctx, strings.NewReader(content))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if ref.Size != int64(len(content)) {
		t.Fatalf("size = %d", ref.Size)
	}
	if !s.Has(ref.Hash) {
		t.Fatal("Has is false after Put")
	}
	rc, err := s.Open(ref.Hash)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer rc.Close()
	got, _ := io.ReadAll(rc)
	if string(got) != content {
		t.Fatalf("content = %q", got)
	}

	// The same content again is the same hash and no error.
	again, err := s.Put(ctx, strings.NewReader(content))
	if err != nil || again.Hash != ref.Hash {
		t.Fatalf("second Put = %+v, %v", again, err)
	}
}

func TestGCRespectsReferences(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	ref, err := s.PutBytes(ctx, []byte("keep me"))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := s.Ref(ctx, ref.Hash, "thread:1"); err != nil {
		t.Fatalf("Ref: %v", err)
	}
	future := time.Now().Add(time.Hour)
	if _, err := s.GC(ctx, future); err != nil {
		t.Fatalf("GC: %v", err)
	}
	if !s.Has(ref.Hash) {
		t.Fatal("GC removed a referenced blob")
	}
	if err := s.UnrefOwner(ctx, "thread:1"); err != nil {
		t.Fatalf("UnrefOwner: %v", err)
	}
	stats, err := s.GC(ctx, future)
	if err != nil {
		t.Fatalf("GC: %v", err)
	}
	if stats.Blobs != 1 {
		t.Fatalf("collected %d blobs, want 1", stats.Blobs)
	}
	if s.Has(ref.Hash) {
		t.Fatal("GC kept an unreferenced blob")
	}
}

func TestGCKeepsYoungBlobs(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	ref, err := s.PutBytes(ctx, []byte("young"))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	// A cutoff in the past leaves the file alone even without a reference.
	if _, err := s.GC(ctx, time.Now().Add(-time.Hour)); err != nil {
		t.Fatalf("GC: %v", err)
	}
	if !s.Has(ref.Hash) {
		t.Fatal("GC removed a blob inside the safety window")
	}
}

func TestRejectsBadHash(t *testing.T) {
	s, _, layout := setup(t)
	if _, err := s.Open("../../etc/passwd"); err == nil {
		t.Fatal("Open accepted a path-like hash")
	}
	if s.Has(strings.Repeat("../", 20)) {
		t.Fatal("Has accepted a path-like hash")
	}
	if p := layout.BlobPath(strings.Repeat("a", 64)); filepath.Base(filepath.Dir(p)) != strings.Repeat("a", 2) {
		t.Fatalf("BlobPath = %s", p)
	}
}
