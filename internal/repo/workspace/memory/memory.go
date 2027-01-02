package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/quota"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store is an in-memory Repository implementation suitable for tests and
// the default storage backend.
type Store struct {
	mu         sync.RWMutex
	workspaces map[string]*agentsv1.Workspace                  // id -> workspace
	bySlug     map[string]string                               // slug -> id
	members    map[string]map[string]*agentsv1.WorkspaceMember // workspaceID -> userID -> member
	creators   map[string]string                               // workspaceID -> userID
	deletions  map[string][]time.Time                          // userID -> when workspaces were deleted that counted for the user
	limits     quota.Source                                    // nil: nothing is limited
}

func New() *Store {
	return &Store{
		workspaces: make(map[string]*agentsv1.Workspace),
		bySlug:     make(map[string]string),
		members:    make(map[string]map[string]*agentsv1.WorkspaceMember),
		creators:   make(map[string]string),
		deletions:  make(map[string][]time.Time),
	}
}

// SetLimits has the store keep to the limits on what it creates.
func (s *Store) SetLimits(limits quota.Source) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits = limits
}

func (s *Store) ListWorkspaces(_ context.Context) ([]*agentsv1.Workspace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*agentsv1.Workspace, 0, len(s.workspaces))
	for _, ws := range s.workspaces {
		out = append(out, proto.Clone(ws).(*agentsv1.Workspace))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetSlug() < out[j].GetSlug() })
	return out, nil
}

func (s *Store) GetWorkspace(_ context.Context, id string) (*agentsv1.Workspace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ws, ok := s.workspaces[id]
	if !ok {
		return nil, workspacerepo.ErrNotFound
	}
	return proto.Clone(ws).(*agentsv1.Workspace), nil
}

func (s *Store) GetWorkspaceBySlug(_ context.Context, slug string) (*agentsv1.Workspace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.bySlug[slug]
	if !ok {
		return nil, workspacerepo.ErrNotFound
	}
	return proto.Clone(s.workspaces[id]).(*agentsv1.Workspace), nil
}

func (s *Store) CreateWorkspace(_ context.Context, ws *agentsv1.Workspace) (*agentsv1.Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.create(ws, func() error { return nil })
}

func (s *Store) CreateWorkspaceFor(ctx context.Context, ws *agentsv1.Workspace, ownerID string, unlimited bool) (*agentsv1.Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	created, err := s.create(ws, func() error {
		if unlimited {
			return nil
		}
		return quota.Check(ctx, s.limits, "", agentsv1.QuotaResource_QUOTA_RESOURCE_WORKSPACES_PER_USER, s.countCreated(ownerID))
	})
	if err != nil {
		return nil, err
	}
	s.creators[ws.GetId()] = ownerID
	s.members[ws.GetId()] = map[string]*agentsv1.WorkspaceMember{ownerID: {
		WorkspaceId: ws.GetId(), UserId: ownerID, Role: "owner", CreatedAt: proto.Clone(ws.GetCreatedAt()).(*timestamppb.Timestamp),
	}}
	return created, nil
}

func (s *Store) CountCreated(_ context.Context, userID string) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return int64(s.countCreated(userID)), nil
}

func (s *Store) countCreated(userID string) int {
	n := 0
	for _, creator := range s.creators {
		if creator == userID {
			n++
		}
	}
	for _, at := range s.deletions[userID] {
		if time.Since(at) < workspacerepo.DeletedCountsFor {
			n++
		}
	}
	return n
}

// takeOver has the workspace not count for the user any more. Callers must hold
// s.mu.
func (s *Store) takeOver(workspaceID, userID string) {
	if s.creators[workspaceID] == userID {
		delete(s.creators, workspaceID)
	}
}

// create stores a workspace if its ID and slug are free and check agrees.
// Callers must hold s.mu.
func (s *Store) create(ws *agentsv1.Workspace, check func() error) (*agentsv1.Workspace, error) {
	if _, ok := s.workspaces[ws.GetId()]; ok {
		return nil, workspacerepo.ErrAlreadyExists
	}
	if _, ok := s.bySlug[ws.GetSlug()]; ok {
		return nil, workspacerepo.ErrAlreadyExists
	}
	if err := check(); err != nil {
		return nil, err
	}
	stored := proto.Clone(ws).(*agentsv1.Workspace)
	s.workspaces[stored.GetId()] = stored
	s.bySlug[stored.GetSlug()] = stored.GetId()
	return proto.Clone(stored).(*agentsv1.Workspace), nil
}

func (s *Store) UpdateWorkspace(_ context.Context, ws *agentsv1.Workspace) (*agentsv1.Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.workspaces[ws.GetId()]
	if !ok {
		return nil, workspacerepo.ErrNotFound
	}
	if existing.GetSlug() != ws.GetSlug() {
		if _, taken := s.bySlug[ws.GetSlug()]; taken {
			return nil, workspacerepo.ErrAlreadyExists
		}
		delete(s.bySlug, existing.GetSlug())
		s.bySlug[ws.GetSlug()] = ws.GetId()
	}
	stored := proto.Clone(ws).(*agentsv1.Workspace)
	stored.CreatedAt = existing.GetCreatedAt()
	s.workspaces[stored.GetId()] = stored
	return proto.Clone(stored).(*agentsv1.Workspace), nil
}

func (s *Store) DeleteWorkspace(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ws, ok := s.workspaces[id]
	if !ok {
		return workspacerepo.ErrNotFound
	}
	if creator, ok := s.creators[id]; ok {
		s.deletions[creator] = append(s.deletions[creator], time.Now())
	}
	delete(s.workspaces, id)
	delete(s.bySlug, ws.GetSlug())
	delete(s.members, id)
	delete(s.creators, id)
	return nil
}

func (s *Store) CountWorkspaces(_ context.Context) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return int64(len(s.workspaces)), nil
}

func (s *Store) ListMembers(_ context.Context, workspaceID string) ([]*agentsv1.WorkspaceMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.members[workspaceID]
	if !ok {
		return nil, nil
	}
	out := make([]*agentsv1.WorkspaceMember, 0, len(m))
	for _, member := range m {
		out = append(out, proto.Clone(member).(*agentsv1.WorkspaceMember))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetUserId() < out[j].GetUserId() })
	return out, nil
}

func (s *Store) ListMembershipsForUser(_ context.Context, userID string) ([]*agentsv1.WorkspaceMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*agentsv1.WorkspaceMember
	for _, members := range s.members {
		if member, ok := members[userID]; ok {
			out = append(out, proto.Clone(member).(*agentsv1.WorkspaceMember))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetWorkspaceId() < out[j].GetWorkspaceId() })
	return out, nil
}

func (s *Store) IsMember(_ context.Context, workspaceID, userID string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.members[workspaceID]
	if !ok {
		return false, nil
	}
	_, ok = m[userID]
	return ok, nil
}

func (s *Store) GetMember(_ context.Context, workspaceID, userID string) (*agentsv1.WorkspaceMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.members[workspaceID]
	if !ok {
		return nil, workspacerepo.ErrNotFound
	}
	member, ok := m[userID]
	if !ok {
		return nil, workspacerepo.ErrNotFound
	}
	return proto.Clone(member).(*agentsv1.WorkspaceMember), nil
}

func (s *Store) AddMember(_ context.Context, member *agentsv1.WorkspaceMember) (*agentsv1.WorkspaceMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.workspaces[member.GetWorkspaceId()]; !ok {
		return nil, workspacerepo.ErrNotFound
	}
	bucket := s.members[member.GetWorkspaceId()]
	if bucket == nil {
		bucket = make(map[string]*agentsv1.WorkspaceMember)
		s.members[member.GetWorkspaceId()] = bucket
	}
	if _, ok := bucket[member.GetUserId()]; ok {
		return nil, workspacerepo.ErrAlreadyExists
	}
	stored := proto.Clone(member).(*agentsv1.WorkspaceMember)
	bucket[stored.GetUserId()] = stored
	return proto.Clone(stored).(*agentsv1.WorkspaceMember), nil
}

func (s *Store) UpdateMember(_ context.Context, member *agentsv1.WorkspaceMember, takeover bool) (*agentsv1.WorkspaceMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.members[member.GetWorkspaceId()][member.GetUserId()]
	if !ok {
		return nil, workspacerepo.ErrNotFound
	}
	stored.Role = member.GetRole()
	if takeover && member.GetRole() != "owner" {
		s.takeOver(member.GetWorkspaceId(), member.GetUserId())
	}
	return proto.Clone(stored).(*agentsv1.WorkspaceMember), nil
}

func (s *Store) RemoveMember(_ context.Context, workspaceID, userID string, takeover bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	bucket, ok := s.members[workspaceID]
	if !ok {
		return workspacerepo.ErrNotFound
	}
	if _, ok := bucket[userID]; !ok {
		return workspacerepo.ErrNotFound
	}
	delete(bucket, userID)
	if takeover {
		s.takeOver(workspaceID, userID)
	}
	return nil
}
