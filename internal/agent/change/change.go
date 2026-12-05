// Package change records what a tool call is about to do so a turn can be
// rolled back, at the level each tool can actually support.
//
//	L1 exact    files named by the plan are copied into the blob store
//	            byte-for-byte before the call runs
//	L2 snapshot a shadow Git repository (its own GIT_DIR) snapshots the
//	            workspace before the first snapshot-level call of a turn
//	L3 none     network calls, writes outside the workspace and external
//	            systems cannot be undone, and the UI says so
//
// The shadow repository never touches the user's own .git and does not require
// the workspace to be a Git repository.
package change

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/store"
	"poietica/internal/agent/tool"
	"poietica/internal/kit/errs"
)

// Options configures a Tracker.
type Options struct {
	Blobs store.BlobStore
	// WorkspaceRoot is the root the plans refer to.
	WorkspaceRoot string
	// ShadowDir is the shadow repository's directory.
	ShadowDir string
	// MaxFiles degrades snapshot tracking to detection above this count.
	MaxFiles int
	// Clock is the time source.
	Clock interface{ Now() time.Time }
}

// PreImage is one file before a call.
type PreImage struct {
	// Path is relative to the workspace root.
	Path    string
	Hash    string
	Mode    os.FileMode
	Existed bool
}

// Entry is one recorded change.
type Entry struct {
	Turn     core.TurnID
	Call     core.CallID
	Level    tool.TrackingLevel
	Pre      []PreImage
	Snapshot string
	Effects  tool.Effects
	At       time.Time
}

// Deps are the collaborators.
type Deps struct {
	Options
	// Emit records a change.recorded event through the session actor.
	Emit func(ctx context.Context, session core.SessionID, data core.ChangeRecordedData)
}

// Tracker records and restores changes.
type Tracker struct {
	deps Deps

	mu       sync.Mutex
	entries  map[core.TurnID][]Entry
	postHash map[string]string // absolute path → hash after our write
	snapped  map[core.TurnID]bool
	snapRev  map[core.TurnID]string
	degraded map[core.TurnID]bool
	gitMu    sync.Mutex
}

// New returns a tracker.
func New(deps Deps) *Tracker {
	if deps.MaxFiles <= 0 {
		deps.MaxFiles = 50_000
	}
	return &Tracker{
		deps: deps, entries: map[core.TurnID][]Entry{},
		postHash: map[string]string{}, snapped: map[core.TurnID]bool{},
		snapRev: map[core.TurnID]string{}, degraded: map[core.TurnID]bool{},
	}
}

func (t *Tracker) now() time.Time {
	if t.deps.Clock != nil {
		return t.deps.Clock.Now()
	}
	return time.Now()
}

// Before implements exec.Tracker. It records exactly what the plan claims,
// never more, so the ledger matches what the tool said it would touch.
func (t *Tracker) Before(ctx context.Context, session core.SessionID, turn core.TurnID, call tool.Call, plan tool.Plan, env tool.Env) error {
	switch plan.Tracking.Level {
	case tool.TrackingExact:
		var pre []PreImage
		for _, path := range plan.Tracking.Paths {
			abs := t.abs(path)
			img, err := t.snapshotFile(ctx, path, abs)
			if err != nil {
				return err
			}
			pre = append(pre, img)
		}
		t.record(session, Entry{Turn: turn, Call: call.ID, Level: tool.TrackingExact, Pre: pre, Effects: plan.Effects, At: t.now()})
		return nil
	case tool.TrackingSnapshot:
		if t.isDegraded(turn) {
			return nil
		}
		rev, err := t.snapshotWorkspace(ctx, turn)
		if err != nil {
			// Snapshot tracking is best effort: a workspace without git or over
			// the file limit degrades to detection rather than blocking tools.
			t.degrade(turn)
			return nil
		}
		t.record(session, Entry{Turn: turn, Call: call.ID, Level: tool.TrackingSnapshot, Snapshot: rev, Effects: plan.Effects, At: t.now()})
		return nil
	}
	if plan.Effects.Has(tool.EffectNetwork) || plan.Effects.Has(tool.EffectExternal) ||
		plan.Effects.Has(tool.EffectOutside) || plan.Effects.Has(tool.EffectDestructive) {
		t.record(session, Entry{Turn: turn, Call: call.ID, Level: tool.TrackingNone, Effects: plan.Effects, At: t.now()})
	}
	return nil
}

// After records the post-write hashes, so Restore can detect later user
// changes instead of overwriting them silently.
func (t *Tracker) After(ctx context.Context, call tool.Call, plan tool.Plan) error {
	if plan.Tracking.Level != tool.TrackingExact {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, path := range plan.Tracking.Paths {
		abs := t.abs(path)
		if hash, err := hashFile(abs); err == nil {
			t.postHash[abs] = hash
		} else {
			delete(t.postHash, abs)
		}
	}
	return nil
}

// Verify implements exec.Tracker: it asks the read state whether a file the
// plan depends on changed while the call waited for approval.
func (t *Tracker) Verify(ctx context.Context, call tool.Call, plan tool.Plan, env tool.Env) error {
	if plan.Tracking.Level != tool.TrackingExact || env.ReadStates == nil {
		return nil
	}
	for _, path := range plan.Tracking.Paths {
		if env.ReadStates.WasModified(path) {
			return fmt.Errorf("%s changed since it was read; read it again", path)
		}
	}
	return nil
}

// abs resolves a plan path against the workspace root.
func (t *Tracker) abs(path string) string {
	if filepath.IsAbs(path) || t.deps.WorkspaceRoot == "" {
		return path
	}
	return filepath.Join(t.deps.WorkspaceRoot, path)
}

// snapshotFile stores a pre-image and returns its descriptor.
func (t *Tracker) snapshotFile(ctx context.Context, path, abs string) (PreImage, error) {
	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return PreImage{Path: path, Existed: false}, nil
		}
		return PreImage{}, err
	}
	f, err := os.Open(abs)
	if err != nil {
		return PreImage{}, err
	}
	defer f.Close()
	ref, err := t.deps.Blobs.Put(ctx, f)
	if err != nil {
		return PreImage{}, err
	}
	return PreImage{Path: path, Hash: ref.Hash, Mode: info.Mode(), Existed: true}, nil
}

// record appends an entry and emits change.recorded.
func (t *Tracker) record(session core.SessionID, e Entry) {
	t.mu.Lock()
	t.entries[e.Turn] = append(t.entries[e.Turn], e)
	t.mu.Unlock()
	if t.deps.Emit != nil {
		var refs []string
		if e.Snapshot != "" {
			refs = append(refs, "snapshot:"+e.Snapshot)
		}
		for _, p := range e.Pre {
			if p.Existed {
				refs = append(refs, p.Hash)
			}
		}
		t.deps.Emit(context.Background(), session, core.ChangeRecordedData{
			Turn: e.Turn, Level: int(e.Level), Refs: refs,
		})
	}
}

// Conflict is a file that changed after the agent wrote it.
type Conflict struct {
	Path string
	// CurrentHash differs from the hash the agent left.
	CurrentHash string
	PostHash    string
}

// FileRestore is one file the rollback can put back.
type FileRestore struct {
	Path string
	Pre  PreImage
}

// RestorePlan is what a rollback can and cannot do for a turn.
type RestorePlan struct {
	Turn core.TurnID
	// Exact files that can be restored byte-for-byte.
	Exact []FileRestore
	// Snapshot is the revision a workspace snapshot can restore to.
	Snapshot string
	// Degraded means the workspace was too large to snapshot; only detection
	// is available.
	Degraded bool
	// Conflicts are exact files changed by the user after the agent wrote them.
	Conflicts []Conflict
	// Irreversible describes effects that cannot be undone.
	Irreversible []string
}

// PlanRestore computes a restore plan for a turn. It reads files; it does not
// modify anything.
func (t *Tracker) PlanRestore(ctx context.Context, turn core.TurnID) (RestorePlan, error) {
	t.mu.Lock()
	entries := append([]Entry(nil), t.entries[turn]...)
	degraded := t.degraded[turn]
	post := map[string]string{}
	for k, v := range t.postHash {
		post[k] = v
	}
	t.mu.Unlock()

	plan := RestorePlan{Turn: turn, Degraded: degraded}
	seen := map[string]bool{}
	var snapshot string
	irreversible := map[string]bool{}
	for _, e := range entries {
		if e.Snapshot != "" {
			snapshot = e.Snapshot
		}
		if e.Level == tool.TrackingNone {
			for _, effect := range effectNames(e.Effects) {
				irreversible[effect] = true
			}
		}
		for _, p := range e.Pre {
			abs := t.abs(p.Path)
			if seen[abs] {
				continue
			}
			seen[abs] = true
			plan.Exact = append(plan.Exact, FileRestore{Path: p.Path, Pre: p})
			if want, ok := post[abs]; ok {
				current, err := hashFile(abs)
				if err != nil {
					current = ""
				}
				if current != want {
					plan.Conflicts = append(plan.Conflicts, Conflict{Path: p.Path, CurrentHash: current, PostHash: want})
				}
			}
		}
	}
	plan.Snapshot = snapshot
	for effect := range irreversible {
		plan.Irreversible = append(plan.Irreversible, effect)
	}
	sort.Strings(plan.Irreversible)
	return plan, nil
}

func effectNames(e tool.Effects) []string {
	var out []string
	if e.Has(tool.EffectNetwork) {
		out = append(out, "network requests")
	}
	if e.Has(tool.EffectExternal) {
		out = append(out, "external systems")
	}
	if e.Has(tool.EffectOutside) {
		out = append(out, "writes outside the workspace")
	}
	if e.Has(tool.EffectDestructive) {
		out = append(out, "destructive commands")
	}
	return out
}

// RestoreResult reports what a rollback did.
type RestoreResult struct {
	Restored []string
	Skipped  []string
}

// Restore restores a turn's exact pre-images and, when one exists, the
// workspace snapshot. Exact conflict policy: the caller decides per conflict;
// this method restores only paths not listed in keep.
func (t *Tracker) Restore(ctx context.Context, turn core.TurnID, keep map[string]bool) (RestoreResult, error) {
	plan, err := t.PlanRestore(ctx, turn)
	if err != nil {
		return RestoreResult{}, err
	}
	var result RestoreResult
	for _, file := range plan.Exact {
		if keep[file.Path] {
			result.Skipped = append(result.Skipped, file.Path)
			continue
		}
		if err := t.restoreFile(ctx, file); err != nil {
			return result, err
		}
		result.Restored = append(result.Restored, file.Path)
	}
	if plan.Snapshot != "" {
		if err := t.restoreSnapshot(ctx, plan.Snapshot); err != nil {
			return result, err
		}
		result.Restored = append(result.Restored, "workspace snapshot")
	}
	return result, nil
}

func (t *Tracker) restoreFile(ctx context.Context, file FileRestore) error {
	abs := t.abs(file.Path)
	if !file.Pre.Existed {
		if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	rc, err := t.deps.Blobs.Open(ctx, file.Pre.Hash)
	if err != nil {
		return fmt.Errorf("change: open pre-image for %s: %w", file.Path, err)
	}
	defer rc.Close()
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	tmp := abs + ".poietica-restore"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, file.Pre.Mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, rc); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, abs)
}

// snapshotWorkspace takes (or returns) this turn's snapshot commit.
func (t *Tracker) snapshotWorkspace(ctx context.Context, turn core.TurnID) (string, error) {
	t.mu.Lock()
	if rev, ok := t.snapshotRev(turn); ok {
		t.mu.Unlock()
		return rev, nil
	}
	t.mu.Unlock()

	t.gitMu.Lock()
	defer t.gitMu.Unlock()
	root := t.deps.WorkspaceRoot
	if root == "" || t.deps.ShadowDir == "" {
		return "", errs.Newf(errs.ErrUnsupported, "change: no shadow directory")
	}
	count, err := countFiles(root, t.deps.MaxFiles)
	if err != nil {
		return "", err
	}
	if count > t.deps.MaxFiles {
		return "", errs.Newf(errs.ErrUnsupported, "change: workspace has more than %d files", t.deps.MaxFiles)
	}
	if err := t.ensureRepo(root); err != nil {
		return "", err
	}
	if _, err := t.git(ctx, "add", "-A"); err != nil {
		return "", err
	}
	msg := "snapshot " + t.now().Format(time.RFC3339Nano)
	if _, err := t.git(ctx, "-c", "user.name=Poietica", "-c", "user.email=poietica@localhost", "commit", "-q", "-m", msg, "--allow-empty"); err != nil {
		return "", err
	}
	rev, err := t.git(ctx, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	rev = strings.TrimSpace(rev)
	t.mu.Lock()
	t.snapshotRevStore(turn, rev)
	t.mu.Unlock()
	return rev, nil
}

// ensureRepo initializes the shadow repository once.
func (t *Tracker) ensureRepo(root string) error {
	if err := os.MkdirAll(t.deps.ShadowDir, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(t.deps.ShadowDir, "HEAD")); err == nil {
		return nil
	}
	if _, err := t.git(nil, "init", "-q"); err != nil {
		return err
	}
	_, err := t.git(nil, "config", "core.worktree", root)
	return err
}

// git runs a git command against the shadow repository. ctx may be nil for
// setup commands.
func (t *Tracker) git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{
		"--git-dir", t.deps.ShadowDir,
		"--work-tree", t.deps.WorkspaceRoot,
	}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Poietica",
		"GIT_AUTHOR_EMAIL=poietica@localhost",
		"GIT_COMMITTER_NAME=Poietica",
		"GIT_COMMITTER_EMAIL=poietica@localhost",
	)
	if ctx != nil {
		cmd = exec.CommandContext(ctx, "git", append([]string{
			"--git-dir", t.deps.ShadowDir,
			"--work-tree", t.deps.WorkspaceRoot,
		}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_TERMINAL_PROMPT=0",
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=Poietica",
			"GIT_AUTHOR_EMAIL=poietica@localhost",
			"GIT_COMMITTER_NAME=Poietica",
			"GIT_COMMITTER_EMAIL=poietica@localhost",
		)
	}
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("change: git %v: %s", args, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", err
	}
	return string(out), nil
}

// restoreSnapshot checks out a snapshot's tree into the workspace.
func (t *Tracker) restoreSnapshot(ctx context.Context, rev string) error {
	t.gitMu.Lock()
	defer t.gitMu.Unlock()
	_, err := t.git(ctx, "checkout", rev, "--", ".")
	return err
}

// degrade turns off snapshot tracking for a turn.
func (t *Tracker) degrade(turn core.TurnID) {
	t.mu.Lock()
	t.degraded[turn] = true
	t.mu.Unlock()
}

func (t *Tracker) isDegraded(turn core.TurnID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.degraded[turn]
}

// snapshots per turn are stored with the entries, but kept separately so a
// turn with several snapshot calls commits only once.
func (t *Tracker) snapshotRev(turn core.TurnID) (string, bool) {
	if !t.snapped[turn] {
		return "", false
	}
	return t.snapRev[turn], true
}

func (t *Tracker) snapshotRevStore(turn core.TurnID, rev string) {
	if t.snapRev == nil {
		t.snapRev = map[core.TurnID]string{}
	}
	t.snapRev[turn] = rev
	t.snapped[turn] = true
}

// countFiles walks root until limit+1 files are seen.
func countFiles(root string, limit int) (int, error) {
	count := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		count++
		if count > limit {
			return filepath.SkipAll
		}
		return nil
	})
	return count, err
}

// hashFile returns the sha256 of a file, or an error when it is missing.
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
