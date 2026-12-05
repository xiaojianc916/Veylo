// Package store declares the ports the agent needs from persistence: the
// append-only event log, projection snapshots, streaming drafts and large
// blobs.
//
// The agent imports only these interfaces. features/conversation implements
// them over SQLite and the CAS; tests use the memory implementations below.
// No SQL and no mygo appears in the agent's dependency graph.
package store

import (
	"context"
	"encoding/json"
	"io"
	"sync"

	"poietica/internal/agent/core"
	"poietica/internal/kit/errs"
)

// EventLog is the single source of truth for session content.
type EventLog interface {
	// Append stores events for session, assigning Seq when it is zero. The
	// session actor is the only writer, which is why this needs no locking
	// contract beyond "call it from one goroutine at a time".
	Append(ctx context.Context, session core.SessionID, events []core.SessionEvent) error
	// Read returns events with Seq > afterSeq, in order, up to limit. A
	// zero limit means "whatever the ring buffer would hold".
	Read(ctx context.Context, session core.SessionID, afterSeq uint64, limit int) ([]core.SessionEvent, error)
	// Head returns the last assigned sequence, or 0 for an empty log.
	Head(ctx context.Context, session core.SessionID) (uint64, error)
	// Delete removes a session's log, for thread deletion.
	Delete(ctx context.Context, session core.SessionID) error
}

// Snapshot is a projection cache at a sequence.
type Snapshot struct {
	Session     core.SessionID
	Seq         uint64
	ProjVersion int
	Data        json.RawMessage
}

// SnapshotStore caches projections so opening a long session is quick.
type SnapshotStore interface {
	// Load returns the newest snapshot whose projection version matches, or
	// ErrNotFound.
	Load(ctx context.Context, session core.SessionID, projVersion int) (Snapshot, error)
	Save(ctx context.Context, snapshot Snapshot) error
}

// Draft is the streaming text of one step, written about once a second so a
// crash can keep the partial answer.
type Draft struct {
	Session core.SessionID
	Step    int
	Text    string
}

// DraftStore keeps the latest draft per session.
type DraftStore interface {
	Put(ctx context.Context, draft Draft) error
	// Get returns the draft and whether one exists.
	Get(ctx context.Context, session core.SessionID) (Draft, bool, error)
	Clear(ctx context.Context, session core.SessionID) error
}

// BlobStore is the content-addressed store for artifacts and pre-images.
type BlobStore interface {
	Put(ctx context.Context, r io.Reader) (core.ArtifactRef, error)
	Open(ctx context.Context, hash string) (io.ReadCloser, error)
	Has(ctx context.Context, hash string) bool
}

// Memory is an in-memory implementation of every port, for tests and for
// headless runs that do not need persistence.
type Memory struct {
	mu    sync.Mutex
	logs  map[core.SessionID][]core.SessionEvent
	snaps map[core.SessionID]Snapshot
	draft map[core.SessionID]Draft
	blobs map[string][]byte
}

// NewMemory returns an empty memory store.
func NewMemory() *Memory {
	return &Memory{
		logs:  map[core.SessionID][]core.SessionEvent{},
		snaps: map[core.SessionID]Snapshot{},
		draft: map[core.SessionID]Draft{},
		blobs: map[string][]byte{},
	}
}

// Append implements EventLog.
func (m *Memory) Append(ctx context.Context, session core.SessionID, events []core.SessionEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	head := uint64(0)
	if existing := m.logs[session]; len(existing) > 0 {
		head = existing[len(existing)-1].Seq
	}
	for i := range events {
		ev := events[i]
		ev.Session = session
		if ev.Seq == 0 {
			head++
			ev.Seq = head
		} else if ev.Seq <= head {
			return errs.Newf(errs.ErrConflict, "event sequence %d is not after %d", ev.Seq, head)
		} else {
			head = ev.Seq
		}
		if ev.Payload != nil {
			ev.Payload = append(json.RawMessage(nil), ev.Payload...)
		}
		m.logs[session] = append(m.logs[session], ev)
		events[i] = ev
	}
	return nil
}

// Read implements EventLog.
func (m *Memory) Read(ctx context.Context, session core.SessionID, afterSeq uint64, limit int) ([]core.SessionEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []core.SessionEvent
	for _, ev := range m.logs[session] {
		if ev.Seq <= afterSeq {
			continue
		}
		out = append(out, ev)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out, nil
}

// Head implements EventLog.
func (m *Memory) Head(ctx context.Context, session core.SessionID) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if list := m.logs[session]; len(list) > 0 {
		return list[len(list)-1].Seq, nil
	}
	return 0, nil
}

// Delete implements EventLog.
func (m *Memory) Delete(ctx context.Context, session core.SessionID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.logs, session)
	delete(m.snaps, session)
	delete(m.draft, session)
	return nil
}

// Load implements SnapshotStore.
func (m *Memory) Load(ctx context.Context, session core.SessionID, projVersion int) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap, ok := m.snaps[session]
	if !ok || snap.ProjVersion != projVersion {
		return Snapshot{}, errs.ErrNotFound
	}
	snap.Data = append(json.RawMessage(nil), snap.Data...)
	return snap, nil
}

// Save implements SnapshotStore.
func (m *Memory) Save(ctx context.Context, snapshot Snapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapshot.Data = append(json.RawMessage(nil), snapshot.Data...)
	m.snaps[snapshot.Session] = snapshot
	return nil
}

// putDraft implements DraftStore.
func (m *Memory) putDraft(ctx context.Context, draft Draft) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.draft[draft.Session] = draft
	return nil
}

// getDraft implements DraftStore.
func (m *Memory) getDraft(ctx context.Context, session core.SessionID) (Draft, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.draft[session]
	return d, ok, nil
}

// clearDraft implements DraftStore.
func (m *Memory) clearDraft(ctx context.Context, session core.SessionID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.draft, session)
	return nil
}

// putBlob implements BlobStore. Memory hashes with a caller-supplied content type;
// it is enough for tests and headless runs, while the real CAS lives in
// base/blob.
func (m *Memory) putBlob(ctx context.Context, r io.Reader) (core.ArtifactRef, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return core.ArtifactRef{}, err
	}
	sum := hashBytes(data)
	m.mu.Lock()
	m.blobs[sum] = append([]byte(nil), data...)
	m.mu.Unlock()
	return core.ArtifactRef{Hash: sum, Size: int64(len(data))}, nil
}

// openBlob implements BlobStore.
func (m *Memory) openBlob(ctx context.Context, hash string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.blobs[hash]
	if !ok {
		return nil, errs.ErrNotFound
	}
	return io.NopCloser(readerOf(data)), nil
}

// hasBlob implements BlobStore.
func (m *Memory) hasBlob(ctx context.Context, hash string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.blobs[hash]
	return ok
}

// Drafts returns a DraftStore over m.
func (m *Memory) Drafts() DraftStore { return memoryDrafts{m} }

// Blobs returns a BlobStore over m.
func (m *Memory) Blobs() BlobStore { return memoryBlobs{m} }

type memoryDrafts struct{ m *Memory }

func (d memoryDrafts) Put(ctx context.Context, draft Draft) error { return d.m.putDraft(ctx, draft) }
func (d memoryDrafts) Get(ctx context.Context, session core.SessionID) (Draft, bool, error) {
	return d.m.getDraft(ctx, session)
}
func (d memoryDrafts) Clear(ctx context.Context, session core.SessionID) error {
	return d.m.clearDraft(ctx, session)
}

type memoryBlobs struct{ m *Memory }

func (b memoryBlobs) Put(ctx context.Context, r io.Reader) (core.ArtifactRef, error) {
	return b.m.putBlob(ctx, r)
}
func (b memoryBlobs) Open(ctx context.Context, hash string) (io.ReadCloser, error) {
	return b.m.openBlob(ctx, hash)
}
func (b memoryBlobs) Has(ctx context.Context, hash string) bool { return b.m.hasBlob(ctx, hash) }
