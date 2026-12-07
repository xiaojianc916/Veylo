package tool

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"sync"
)

// ReadState remembers the content hash a file had when a tool read it. Before a
// write, the change tracker asks whether the file still has that hash: if the
// user changed it while the call waited for approval, the call fails instead of
// overwriting the newer content.
type ReadState struct {
	mu     sync.Mutex
	hashes map[string]string
}

func NewReadState() *ReadState {
	return &ReadState{hashes: map[string]string{}}
}

// MarkRead records the hash of the content the model was shown.
func (r *ReadState) MarkRead(path, hash string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.hashes[path] = hash
	r.mu.Unlock()
}

// WasModified reports that the file changed since it was read. A file that no
// longer exists counts as modified, because the write would recreate it.
func (r *ReadState) WasModified(path string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	want, ok := r.hashes[path]
	r.mu.Unlock()
	if !ok {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) != want
}
