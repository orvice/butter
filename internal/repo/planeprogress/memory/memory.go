package planprogressmemory

import (
	"context"
	"go.orx.me/apps/butter/internal/repo/planeprogress"
	plane "go.orx.me/apps/butter/internal/runtime/plane"
	"sort"
	"sync"
	"time"
)

type Store struct {
	mu   sync.RWMutex
	rows map[[2]string]planeprogress.Record
}

var _ planeprogress.Repository = (*Store)(nil)

func New() *Store                                    { return &Store{rows: map[[2]string]planeprogress.Record{}} }
func (s *Store) EnsureIndexes(context.Context) error { return nil }
func (s *Store) EmitProgress(_ context.Context, e *plane.Event, p plane.ProgressEvent) error {
	if e == nil {
		return planeprogress.ErrNoEvent
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := [2]string{e.WorkspaceID, p.Key}
	if old, ok := s.rows[id]; ok && old.Sequence >= p.Sequence {
		return nil
	}
	s.rows[id] = planeprogress.Record{Key: p.Key, WorkspaceID: e.WorkspaceID, AppID: e.AppID, InstallationID: e.InstallationID, RunID: e.AgentRunID, ActivityID: e.ActivityID, WorkflowID: p.WorkflowID, DeliveryID: p.DeliveryID, Sequence: p.Sequence, State: string(p.State), Error: p.Error, UpdatedAt: time.Now().UTC()}
	return nil
}
func (s *Store) List(_ context.Context, q planeprogress.Query) ([]planeprogress.Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]planeprogress.Record, 0)
	for _, r := range s.rows {
		if r.WorkspaceID != q.WorkspaceID || (q.AppID != "" && r.AppID != q.AppID) || (q.InstallationID != "" && r.InstallationID != q.InstallationID) || (q.RunID != "" && r.RunID != q.RunID) || (q.ActivityID != "" && r.ActivityID != q.ActivityID) {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].Sequence > out[j].Sequence
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}
