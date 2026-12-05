package session

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"poietica/internal/agent/core"
)

// CheckpointService snapshots a workspace at a message boundary and restores
// it later. It is intentionally a file copy rather than a git dependency: the
// app must work in folders that are not repositories. Large files and build
// caches are skipped; the checkpoint records how many files it captured.
type CheckpointService struct {
	meta *CheckpointStore
	root string
}

// NewCheckpointService stores snapshots under root.
func NewCheckpointService(meta *CheckpointStore, root string) *CheckpointService {
	return &CheckpointService{meta: meta, root: root}
}

const (
	maxCheckpointFiles = 2000
	maxCheckpointBytes = 2 << 20
)

var checkpointSkip = map[string]bool{
	".git": true, "node_modules": true, ".cache": true, ".next": true,
	"dist": true, "build": true, "target": true, ".venv": true, "venv": true,
	"__pycache__": true, ".idea": true, ".vscode": true,
}

// Create copies the workspace into a new checkpoint directory.
func (s *CheckpointService) Create(sessionID, messageID string, seq int64, workspace string) (Checkpoint, error) {
	if strings.TrimSpace(workspace) == "" {
		return Checkpoint{}, fmt.Errorf("checkpoint: no workspace")
	}
	id := core.NewID("cp")
	dest := filepath.Join(s.root, sessionID, id)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return Checkpoint{}, err
	}
	files, err := copyTree(workspace, dest, s.root)
	if err != nil {
		return Checkpoint{}, err
	}
	return s.meta.Add(Checkpoint{
		ID: id, SessionID: sessionID, MessageID: messageID,
		Sequence: seq, Path: dest, Files: files,
	})
}

// Restore copies a checkpoint back over the workspace. It does not delete
// files created after the checkpoint; that is a deliberate conservative
// choice, and the caller reports it as a partial restore.
func (s *CheckpointService) Restore(cp Checkpoint, workspace string) error {
	if cp.Path == "" {
		return fmt.Errorf("checkpoint %s has no snapshot", cp.ID)
	}
	_, err := copyTree(cp.Path, workspace, "")
	return err
}

// Latest returns the newest checkpoint at or before seq.
func (s *CheckpointService) Latest(sessionID string, seq int64) (Checkpoint, bool, error) {
	return s.meta.LatestAtOrBefore(sessionID, seq)
}

// List returns a session's checkpoints.
func (s *CheckpointService) List(sessionID string) ([]Checkpoint, error) {
	return s.meta.List(sessionID)
}

func copyTree(src, dst, root string) (int, error) {
	count := 0
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // unreadable entries are skipped, not fatal
		}
		if count >= maxCheckpointFiles {
			return filepath.SkipAll
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return nil
		}
		if info.IsDir() {
			if checkpointSkip[info.Name()] {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !info.Mode().IsRegular() || info.Size() > maxCheckpointBytes {
			return nil
		}
		if inside(path, root) {
			return nil
		}
		target := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := copyFile(path, target); err != nil {
			return nil
		}
		count++
		return nil
	})
	return count, err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func inside(path, root string) bool {
	if root == "" {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && rel != "..")
}
