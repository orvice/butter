// Package memory implements bark.Repository in process memory for local
// development and tests.
package memory

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type record struct {
	dest              *agentsv1.BarkDestination
	credential        barkrepo.Credential
	credentialUpdated time.Time
}

// Store implements bark.Repository.
type Store struct {
	mu    sync.RWMutex
	items map[string]map[string]*record // workspaceID -> id -> record
}

var _ barkrepo.Repository = (*Store)(nil)

func New() *Store {
	return &Store{items: map[string]map[string]*record{}}
}

func (s *Store) EnsureIndexes(context.Context) error { return nil }

// materialize clones the stored Destination and stamps the derived fields,
// mirroring what the mongo decoder does on every read.
func (r *record) materialize(workspaceID string) *agentsv1.BarkDestination {
	dest := proto.Clone(r.dest).(*agentsv1.BarkDestination)
	dest.WorkspaceId = workspaceID
	dest.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_MISSING
	dest.CredentialUpdatedAt = nil
	if r.credential.Set() {
		dest.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_SET
		if !r.credentialUpdated.IsZero() {
			dest.CredentialUpdatedAt = timestamppb.New(r.credentialUpdated)
		}
	}
	return dest
}

// sanitize strips derived fields before storage so they can never contradict
// the credential record.
func sanitize(dest *agentsv1.BarkDestination) *agentsv1.BarkDestination {
	stored := proto.Clone(dest).(*agentsv1.BarkDestination)
	stored.WorkspaceId = ""
	stored.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_UNSPECIFIED
	stored.CredentialUpdatedAt = nil
	return stored
}

func (s *Store) List(_ context.Context, workspaceID string) ([]*agentsv1.BarkDestination, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*agentsv1.BarkDestination, 0, len(s.items[workspaceID]))
	for _, r := range s.items[workspaceID] {
		out = append(out, r.materialize(workspaceID))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].GetKey() < out[j].GetKey() })
	return out, nil
}

func (s *Store) Get(_ context.Context, workspaceID, id string) (*agentsv1.BarkDestination, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.items[workspaceID][id]
	if !ok {
		return nil, fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrNotFound)
	}
	return r.materialize(workspaceID), nil
}

func (s *Store) Create(_ context.Context, workspaceID string, dest *agentsv1.BarkDestination, cred barkrepo.Credential) (*agentsv1.BarkDestination, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := dest.GetId()
	if _, ok := s.items[workspaceID][id]; ok {
		return nil, fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrKeyExists)
	}
	for _, r := range s.items[workspaceID] {
		if r.dest.GetKey() == dest.GetKey() {
			return nil, fmt.Errorf("bark destination key %q: %w", dest.GetKey(), barkrepo.ErrKeyExists)
		}
	}
	stored := sanitize(dest)
	now := timestamppb.New(time.Now().UTC())
	stored.CreatedAt = now
	stored.UpdatedAt = now
	r := &record{dest: stored}
	if cred.Set() {
		r.credential = cred
		r.credentialUpdated = time.Now().UTC()
	}
	if s.items[workspaceID] == nil {
		s.items[workspaceID] = map[string]*record{}
	}
	s.items[workspaceID][id] = r
	return r.materialize(workspaceID), nil
}

func (s *Store) Update(_ context.Context, workspaceID string, dest *agentsv1.BarkDestination) (*agentsv1.BarkDestination, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.items[workspaceID][dest.GetId()]
	if !ok {
		return nil, fmt.Errorf("bark destination %q: %w", dest.GetId(), barkrepo.ErrNotFound)
	}
	stored := sanitize(dest)
	stored.Key = prev.dest.GetKey()
	stored.CreatedAt = prev.dest.GetCreatedAt()
	stored.UpdatedAt = timestamppb.New(time.Now().UTC())
	prev.dest = stored
	return prev.materialize(workspaceID), nil
}

func (s *Store) Delete(_ context.Context, workspaceID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[workspaceID][id]; !ok {
		return fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrNotFound)
	}
	delete(s.items[workspaceID], id)
	return nil
}

func (s *Store) SetCredential(_ context.Context, workspaceID, id string, cred barkrepo.Credential) (*agentsv1.BarkDestination, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.items[workspaceID][id]
	if !ok {
		return nil, fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrNotFound)
	}
	if cred.Set() {
		r.credential = cred
		r.credentialUpdated = time.Now().UTC()
	} else {
		r.credential = barkrepo.Credential{}
		r.credentialUpdated = time.Time{}
	}
	return r.materialize(workspaceID), nil
}

func (s *Store) GetCredential(_ context.Context, workspaceID, id string) (barkrepo.Credential, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.items[workspaceID][id]
	if !ok {
		return barkrepo.Credential{}, fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrNotFound)
	}
	if !r.credential.Set() {
		return barkrepo.Credential{}, fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrNoCredential)
	}
	return r.credential, nil
}
