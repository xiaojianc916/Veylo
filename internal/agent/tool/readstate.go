package tool

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"sync"
	"time"
)

// ReadEntry is what one successful Read or Write left in the model's context:
// the view it saw, the content digest and the file identity at that moment.
// Edit and Write use it for read-before-write and staleness checks, and Read
// uses it to answer a repeated identical read with a short "unchanged" stub
// instead of paying for the same bytes twice.
type ReadEntry struct {
	// Content is the text the model was shown. It is empty for a partial view
	// that was truncated by the output budget.
	Content string
	Hash    string
	Offset  int
	Limit   int
	Size    int64
	ModTime time.Time
	// Partial marks a view truncated by the token cap, which must never
	// satisfy read-before-edit.
	Partial bool
	// Source is "read", "write", "edit" or "patch"; only a read view is
	// eligible for the unchanged stub.
	Source string
	// Mode keeps the file mode across an atomic rewrite.
	Mode os.FileMode
}

// ReadState remembers what the model has seen. It is per session and shared by
// every tool call in that session.
type ReadState struct {
	mu      sync.Mutex
	entries map[string]ReadEntry
}

func NewReadState() *ReadState {
	return &ReadState{entries: map[string]ReadEntry{}}
}

// MarkRead records the hash of the content the model was shown. It is the
// small interface the change tracker depends on; tools that want the full view
// use Remember.
func (r *ReadState) MarkRead(path, hash string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	entry := r.entries[path]
	entry.Hash = hash
	entry.Source = "read"
	r.entries[path] = entry
	r.mu.Unlock()
}

// Remember stores a complete view.
func (r *ReadState) Remember(path string, entry ReadEntry) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.entries[path] = entry
	r.mu.Unlock()
}

// Entry returns the last recorded view for a path.
func (r *ReadState) Entry(path string) (ReadEntry, bool) {
	if r == nil {
		return ReadEntry{}, false
	}
	r.mu.Lock()
	entry, ok := r.entries[path]
	r.mu.Unlock()
	return entry, ok
}

// Forget drops a path, so a tool that failed after invalidating it cannot
// leave a stale read credential behind.
func (r *ReadState) Forget(path string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.entries, path)
	r.mu.Unlock()
}

// WasModified reports that the file changed since it was read. A file that no
// longer exists counts as modified, because the write would recreate it.
func (r *ReadState) WasModified(path string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	want, ok := r.entries[path]
	r.mu.Unlock()
	if !ok {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) != want.Hash
}

// HashBytes is the digest used for read-state entries.
func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
