package modelgroup

import (
	"sync/atomic"
	"time"

	"google.golang.org/adk/v2/model"
)

// Member binds a workspace provider name, actual model name, and LLM client.
type Member struct {
	Provider string
	Model    string
	LLM      model.LLM
}

// Snapshot is the member list and policy used for one generation.
type Snapshot struct {
	WorkspaceID        string
	GroupID            string
	Name               string
	Members            []Member
	FirstOutputTimeout time.Duration
}

// SnapshotSource supplies the snapshot at generation start.
type SnapshotSource interface {
	Load() Snapshot
}

// AtomicSnapshot holds a snapshot that can be swapped between generations.
type AtomicSnapshot struct {
	ptr atomic.Pointer[Snapshot]
}

// NewAtomicSnapshot stores the initial snapshot.
func NewAtomicSnapshot(s Snapshot) *AtomicSnapshot {
	a := &AtomicSnapshot{}
	a.Store(s)
	return a
}

// Load returns the current snapshot.
func (a *AtomicSnapshot) Load() Snapshot {
	if p := a.ptr.Load(); p != nil {
		return *p
	}
	return Snapshot{}
}

// Store replaces the snapshot for later generations.
func (a *AtomicSnapshot) Store(s Snapshot) {
	snapshot := s
	a.ptr.Store(&snapshot)
}

// DefaultFirstOutputTimeout returns the effective timeout (0 → 60s).
func DefaultFirstOutputTimeout(d time.Duration) time.Duration {
	if d == 0 {
		return 60 * time.Second
	}
	return d
}
