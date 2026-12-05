package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// FileState is what the executor remembers about a file the model read.
type FileState struct {
	Path    string    `json:"path"`
	Hash    string    `json:"hash"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
	ReadAt  time.Time `json:"read_at"`
}

// ReadState tracks files read during a session. It powers the "read before
// edit" guard and the "file unchanged" short-circuit: a re-read of an
// unchanged file can return a short note instead of the whole body.
type ReadState struct {
	mu    sync.Mutex
	files map[string]FileState
}

// NewReadState returns an empty tracker.
func NewReadState() *ReadState { return &ReadState{files: map[string]FileState{}} }

// MarkRead records a read. content is hashed; the full body is not retained.
func (s *ReadState) MarkRead(path string, content []byte, mod time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := sha256.Sum256(content)
	s.files[cleanPath(path)] = FileState{
		Path: cleanPath(path), Hash: hex.EncodeToString(sum[:]), Size: int64(len(content)),
		ModTime: mod, ReadAt: time.Now(),
	}
}

// WasRead reports whether path was read in this session.
func (s *ReadState) WasRead(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.files[cleanPath(path)]
	return ok
}

// Unchanged reports whether the on-disk file still matches the last read.
func (s *ReadState) Unchanged(path string) (bool, FileState) {
	s.mu.Lock()
	st, ok := s.files[cleanPath(path)]
	s.mu.Unlock()
	if !ok {
		return false, FileState{}
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != st.Size || !info.ModTime().Equal(st.ModTime) {
		return false, st
	}
	return true, st
}

// MarkEdited invalidates a read after a write/edit. The next edit must read
// again, which is what prevents blind overwrites of concurrent changes.
func (s *ReadState) MarkEdited(path string) {
	s.mu.Lock()
	delete(s.files, cleanPath(path))
	s.mu.Unlock()
}

// Invalidate removes one path.
func (s *ReadState) Invalidate(path string) {
	s.mu.Lock()
	delete(s.files, cleanPath(path))
	s.mu.Unlock()
}

// Clear resets the session.
func (s *ReadState) Clear() {
	s.mu.Lock()
	s.files = map[string]FileState{}
	s.mu.Unlock()
}

// Snapshot returns a copy for diagnostics.
func (s *ReadState) Snapshot() []FileState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]FileState, 0, len(s.files))
	for _, st := range s.files {
		out = append(out, st)
	}
	return out
}

func cleanPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}
