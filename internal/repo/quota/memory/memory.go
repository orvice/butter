// Package memory implements quota.Repository in memory.
package memory

import (
	"context"
	"maps"
	"sync"

	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store also keeps count of what the memory stores of agent files, skills and
// sessions hold, since their limit is on all of it together.
type Store struct {
	mu     sync.RWMutex
	limits map[string]quota.Limits // by workspace
	stored map[string]int64        // bytes, by workspace
}

var _ quota.Repository = (*Store)(nil)

func New() *Store { return &Store{limits: map[string]quota.Limits{}, stored: map[string]int64{}} }

func (s *Store) Limit(_ context.Context, workspaceID string, resource agentsv1.QuotaResource) (quota.Limit, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.limit(workspaceID, resource), nil
}

func (s *Store) limit(workspaceID string, resource agentsv1.QuotaResource) quota.Limit {
	for _, id := range []string{workspaceID, ""} {
		if limit, ok := s.limits[id][resource]; ok {
			return limit
		}
	}
	return quota.Limit{Unlimited: true}
}

// TakeStorage counts needed more bytes for the workspace, fewer if it is negative,
// or returns an *quota.ExceededError. On a nil Store nothing is counted or limited,
// nor is what no workspace has.
func (s *Store) TakeStorage(workspaceID string, needed int64) error {
	if s == nil || workspaceID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.limit(workspaceID, agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES).CheckMore(s.stored[workspaceID], needed); err != nil {
		return err
	}
	s.stored[workspaceID] += needed
	return nil
}

// AddStorage is TakeStorage for what is stored whatever the limit.
func (s *Store) AddStorage(workspaceID string, bytes int64) {
	if s == nil || workspaceID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stored[workspaceID] += bytes
}

func (s *Store) StorageUsed(_ context.Context, workspaceID string) (map[string]int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if workspaceID != "" {
		return map[string]int64{workspaceID: s.stored[workspaceID]}, nil
	}
	return maps.Clone(s.stored), nil
}

func (s *Store) Get(_ context.Context, workspaceID string) (quota.Limits, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return clone(s.limits[workspaceID]), nil
}

func (s *Store) List(context.Context) (map[string]quota.Limits, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]quota.Limits, len(s.limits))
	for id, limits := range s.limits {
		if len(limits) > 0 {
			out[id] = clone(limits)
		}
	}
	return out, nil
}

func (s *Store) Change(_ context.Context, workspaceID string, set quota.Limits, remove []agentsv1.QuotaResource) (quota.Limits, error) {
	for _, limit := range set {
		if !limit.Unlimited && limit.Max < 0 {
			return nil, quota.ErrNegative
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := clone(s.limits[workspaceID])
	after := clone(before)
	for _, resource := range remove {
		delete(after, resource)
	}
	for resource, limit := range set {
		if limit.Unlimited {
			limit.Max = 0
		}
		after[resource] = limit
	}
	s.limits[workspaceID] = after
	return before, nil
}

func clone(limits quota.Limits) quota.Limits {
	out := make(quota.Limits, len(limits))
	maps.Copy(out, limits)
	return out
}
