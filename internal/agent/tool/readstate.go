package tool

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"sync"
	"time"
)

type ReadEntry struct {
	Content string
	Hash    string
	Offset  int
	Limit   int
	Size    int64
	ModTime time.Time
	// Partial marks a view truncated by the token cap, which must never
	// satisfy read-before-edit.
	Partial bool
	Source  string
	Mode    os.FileMode
}

type ReadState struct {
	mu      sync.Mutex
	entries map[string]ReadEntry
}

func NewReadState() *ReadState {
	return &ReadState{entries: map[string]ReadEntry{}}
}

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

func (r *ReadState) Remember(path string, entry ReadEntry) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.entries[path] = entry
	r.mu.Unlock()
}

func (r *ReadState) Entry(path string) (ReadEntry, bool) {
	if r == nil {
		return ReadEntry{}, false
	}
	r.mu.Lock()
	entry, ok := r.entries[path]
	r.mu.Unlock()
	return entry, ok
}

func (r *ReadState) Forget(path string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.entries, path)
	r.mu.Unlock()
}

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

func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
