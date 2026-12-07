package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"path/filepath"

	"veylo/internal/agent/change"
	"veylo/internal/agent/core"
	"veylo/internal/agent/exec"
	"veylo/internal/agent/session"
	"veylo/internal/base/blob"
	"veylo/internal/contract"
)

// agentBlobs adapts the content-addressed store to the agent's port. The two
// differ only in whether context is passed and in the artifact type, which is
// the agent core's own.
type agentBlobs struct{ s *blob.Store }

func (b agentBlobs) Put(ctx context.Context, r io.Reader) (core.ArtifactRef, error) {
	ref, err := b.s.Put(ctx, r)
	return core.ArtifactRef{Hash: ref.Hash, Size: ref.Size}, err
}

func (b agentBlobs) Open(_ context.Context, hash string) (io.ReadCloser, error) {
	return b.s.Open(hash)
}

func (b agentBlobs) Has(_ context.Context, hash string) bool { return b.s.Has(hash) }

func (b agentBlobs) Ref(ctx context.Context, hash, owner string) error {
	return b.s.Ref(ctx, hash, owner)
}

func (b agentBlobs) UnrefOwner(ctx context.Context, owner string) error {
	return b.s.UnrefOwner(ctx, owner)
}

// changeTracker builds the rollback tracker of one session. Exact tracking
// stores file pre-images in the CAS before a write; snapshot tracking keeps a
// shadow Git repo under <data>/shadow/<workspace-hash>, never touching the
// user's own .git.
func (a *App) changeTracker(root string) (*change.Tracker, session.Rewinder) {
	if root == "" || a.blobs == nil {
		return nil, nil
	}
	sum := sha256.Sum256([]byte(root))
	shadow := filepath.Join(a.paths.Dir, "shadow", hex.EncodeToString(sum[:])[:16])
	t := change.New(change.Deps{
		Options: change.Options{
			Blobs:         agentBlobs{a.blobs},
			WorkspaceRoot: root,
			ShadowDir:     shadow,
			MaxFiles:      50_000,
		},
		Emit: func(ctx context.Context, sessionID core.SessionID, data core.ChangeRecordedData) {
			if a.conv == nil {
				return
			}
			payload, err := json.Marshal(data)
			if err != nil {
				return
			}
			_ = a.conv.AppendEvent(ctx, contract.ThreadID(sessionID), core.SessionEvent{
				Type: core.TypeChangeRecorded, Turn: data.Turn, Payload: payload,
			})
		},
	})
	return t, changeRewinder{t: t}
}

// changeTrackerDeps packages the two ports the runtime needs.
func (a *App) changeTrackerDeps(root string) (exec.Tracker, session.Rewinder) {
	t, r := a.changeTracker(root)
	if t == nil {
		return nil, nil
	}
	return t, r
}

// changeRewinder adapts the change package to the session's rewind types, so
// the actor never imports change.
type changeRewinder struct{ t *change.Tracker }

func (c changeRewinder) PlanRestore(ctx context.Context, turn core.TurnID) (session.RestorePlan, error) {
	plan, err := c.t.PlanRestore(ctx, turn)
	if err != nil {
		return session.RestorePlan{}, err
	}
	out := session.RestorePlan{
		Turn: plan.Turn, Snapshot: plan.Snapshot, Degraded: plan.Degraded,
		Irreversible: plan.Irreversible,
	}
	for _, f := range plan.Exact {
		out.Exact = append(out.Exact, session.RestoreFile{Path: f.Path, Existed: f.Pre.Existed, Hash: f.Pre.Hash})
	}
	for _, c := range plan.Conflicts {
		out.Conflicts = append(out.Conflicts, session.RestoreConflict{
			Path: c.Path, CurrentHash: c.CurrentHash, PostHash: c.PostHash,
		})
	}
	return out, nil
}

func (c changeRewinder) Restore(ctx context.Context, turn core.TurnID, keep map[string]bool) (session.RestoreResult, error) {
	res, err := c.t.Restore(ctx, turn, keep)
	if err != nil {
		return session.RestoreResult{}, err
	}
	return session.RestoreResult{Restored: res.Restored, Skipped: res.Skipped}, nil
}
