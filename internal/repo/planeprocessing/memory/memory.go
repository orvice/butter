package memory

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	planeprocessing "go.orx.me/apps/butter/internal/repo/planeprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type Store struct {
	mu      sync.RWMutex
	records map[string]*agentsv1.PlaneProcessingRecord
	keys    map[string]string
	claims  map[string]planeprocessing.Claim
}

func New() *Store {
	return &Store{records: map[string]*agentsv1.PlaneProcessingRecord{}, keys: map[string]string{}, claims: map[string]planeprocessing.Claim{}}
}
func (s *Store) EnsureIndexes(context.Context) error { return nil }
func (s *Store) Create(_ context.Context, r *agentsv1.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := planeprocessing.BusinessKey(r)
	if _, ok := s.keys[key]; ok {
		return nil, planeprocessing.ErrDuplicate
	}
	c := planeprocessing.Normalize(r)
	s.records[c.Id] = c
	s.keys[key] = c.Id
	return proto.Clone(c).(*agentsv1.PlaneProcessingRecord), nil
}
func (s *Store) Get(_ context.Context, ws, id string) (*agentsv1.PlaneProcessingRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[id]
	if !ok || r.GetWorkspaceId() != ws {
		return nil, planeprocessing.ErrNotFound
	}
	return proto.Clone(r).(*agentsv1.PlaneProcessingRecord), nil
}

func (s *Store) Claim(_ context.Context, ws, app, installation, run, owner string, expiry time.Time) (planeprocessing.Claim, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := planeprocessing.RunKey(ws, app, installation, run)
	c, ok := s.claims[key]
	now := time.Now()
	if ok && c.ExpiresAt.After(now) {
		return planeprocessing.Claim{}, planeprocessing.ErrClaimConflict
	}
	c.Owner = owner
	c.Revision++
	c.Fence++
	c.ExpiresAt = expiry
	s.claims[key] = c
	return c, nil
}
func (s *Store) Renew(_ context.Context, key string, in planeprocessing.Claim, expiry time.Time) (planeprocessing.Claim, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.claims[key]
	if !ok || c.Owner != in.Owner || c.Revision != in.Revision || c.Fence != in.Fence || !c.ExpiresAt.After(time.Now()) {
		return planeprocessing.Claim{}, planeprocessing.ErrClaimExpired
	}
	c.ExpiresAt = expiry
	s.claims[key] = c
	return c, nil
}
func (s *Store) Complete(_ context.Context, key string, in planeprocessing.Claim) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.claims[key]
	if !ok || c.Owner != in.Owner || c.Revision != in.Revision || c.Fence != in.Fence || !c.ExpiresAt.After(time.Now()) {
		return planeprocessing.ErrClaimExpired
	}
	c.Owner, c.ExpiresAt = "", time.Time{}
	s.claims[key] = c
	return nil
}
func (s *Store) List(_ context.Context, f planeprocessing.Filter) ([]*agentsv1.PlaneProcessingRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []*agentsv1.PlaneProcessingRecord{}
	for _, r := range s.records {
		if f.WorkspaceID != "" && r.GetWorkspaceId() != f.WorkspaceID || f.AppID != "" && r.GetAppId() != f.AppID || f.Status != 0 && r.GetStatus() != f.Status {
			continue
		}
		out = append(out, proto.Clone(r).(*agentsv1.PlaneProcessingRecord))
	}
	slices.SortFunc(out, func(a, b *agentsv1.PlaneProcessingRecord) int {
		return cmp.Or(b.GetReceivedAt().AsTime().Compare(a.GetReceivedAt().AsTime()), cmp.Compare(b.GetId(), a.GetId()))
	})
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (s *Store) Project(_ context.Context, r *agentsv1.PlaneProcessingRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := planeprocessing.BusinessKey(r)
	id := s.keys[key]
	out := planeprocessing.MergeProjection(s.records[id], r)
	s.keys[key] = out.Id
	s.records[out.Id] = out
	return nil
}

func (s *Store) FindByEvent(_ context.Context, r *agentsv1.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	old := s.records[s.keys[planeprocessing.BusinessKey(r)]]
	if old == nil {
		return nil, planeprocessing.ErrNotFound
	}
	return proto.Clone(old).(*agentsv1.PlaneProcessingRecord), nil
}
