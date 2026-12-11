package modelgroup

import (
	"sync"
	"sync/atomic"
)

// Registry tracks process-local rotation cursors per workspace group.
type Registry struct {
	mu      sync.Mutex
	cursors map[string]*atomic.Uint64
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{cursors: make(map[string]*atomic.Uint64)}
}

func (r *Registry) cursorKey(workspaceID, groupID string) string {
	return workspaceID + "\x00" + groupID
}

func (r *Registry) counter(workspaceID, groupID string) *atomic.Uint64 {
	key := r.cursorKey(workspaceID, groupID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.cursors[key]; ok {
		return c
	}
	c := &atomic.Uint64{}
	r.cursors[key] = c
	return c
}

// NextTicket advances the group cursor once and returns the ticket for this generation.
func (r *Registry) NextTicket(workspaceID, groupID string) uint64 {
	c := r.counter(workspaceID, groupID)
	return c.Add(1) - 1
}