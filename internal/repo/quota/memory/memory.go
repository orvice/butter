// Package memory implements quota.Repository in memory.
package memory

import (
	"context"
	"maps"
	"sync"

	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type Store struct {
	mu     sync.RWMutex
	limits map[string]quota.Limits // by workspace
}

var _ quota.Repository = (*Store)(nil)

func New() *Store { return &Store{limits: map[string]quota.Limits{}} }

func (s *Store) Limit(_ context.Context, workspaceID string, resource agentsv1.QuotaResource) (quota.Limit, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, id := range []string{workspaceID, ""} {
		if limit, ok := s.limits[id][resource]; ok {
			return limit, nil
		}
	}
	return quota.Limit{Unlimited: true}, nil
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
