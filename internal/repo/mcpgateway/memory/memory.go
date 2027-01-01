// Package memory implements the mcpgateway repositories in memory.
package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/mcpgateway"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements mcpgateway.KeyRepository and mcpgateway.CallRepository in
// memory, for tests and the memory backend.
type Store struct {
	mu     sync.RWMutex
	keys   map[string]*agentsv1.MCPGatewayKey
	byHash map[string]string // secret hash → key ID, revoked keys included
	calls  map[string]*agentsv1.MCPGatewayCall
}

var (
	_ mcpgateway.KeyRepository  = (*Store)(nil)
	_ mcpgateway.CallRepository = (*Store)(nil)
)

func New() *Store {
	return &Store{
		keys:   map[string]*agentsv1.MCPGatewayKey{},
		byHash: map[string]string{},
		calls:  map[string]*agentsv1.MCPGatewayCall{},
	}
}

func clone[M proto.Message](m M) M { return proto.Clone(m).(M) }

// --- Keys ------------------------------------------------------------------

func (s *Store) ListKeys(_ context.Context, workspaceID string) ([]*agentsv1.MCPGatewayKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*agentsv1.MCPGatewayKey, 0, len(s.keys))
	for _, key := range s.keys {
		if key.GetWorkspaceId() == workspaceID {
			out = append(out, clone(key))
		}
	}
	slices.SortFunc(out, func(a, b *agentsv1.MCPGatewayKey) int {
		return cmp.Or(b.GetCreatedAt().AsTime().Compare(a.GetCreatedAt().AsTime()), strings.Compare(b.GetId(), a.GetId()))
	})
	return out, nil
}

func (s *Store) CreateKey(_ context.Context, key *agentsv1.MCPGatewayKey, secretHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.keys[key.GetId()]; taken {
		return fmt.Errorf("mcp gateway key %q already exists", key.GetId())
	}
	if _, taken := s.byHash[secretHash]; taken {
		return fmt.Errorf("the secret of mcp gateway key %q is taken", key.GetId())
	}
	s.keys[key.GetId()] = clone(key)
	s.byHash[secretHash] = key.GetId()
	return nil
}

// find returns the stored key. The caller holds the lock.
func (s *Store) find(workspaceID, id string) (*agentsv1.MCPGatewayKey, error) {
	key, ok := s.keys[id]
	if !ok || key.GetWorkspaceId() != workspaceID {
		return nil, mcpgateway.ErrNotFound
	}
	return key, nil
}

func (s *Store) SetGrants(_ context.Context, workspaceID, id string, grants []*agentsv1.MCPGatewayGrant) (*agentsv1.MCPGatewayKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.find(workspaceID, id)
	if err != nil {
		return nil, err
	}
	if key.GetRevoked() {
		return nil, mcpgateway.ErrNotFound
	}
	key.Grants = clone(&agentsv1.MCPGatewayKey{Grants: grants}).GetGrants()
	return clone(key), nil
}

func (s *Store) RevokeKey(_ context.Context, workspaceID, id string) (*agentsv1.MCPGatewayKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.find(workspaceID, id)
	if err != nil {
		return nil, err
	}
	key.Revoked = true
	return clone(key), nil
}

func (s *Store) LookupKey(_ context.Context, secretHash string, now time.Time) (*agentsv1.MCPGatewayKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key, ok := s.keys[s.byHash[secretHash]]
	if !ok || key.GetRevoked() || (key.GetExpiresAt() != nil && !key.GetExpiresAt().AsTime().After(now)) {
		return nil, mcpgateway.ErrNotFound
	}
	return clone(key), nil
}

func (s *Store) TouchKey(_ context.Context, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, ok := s.keys[id]
	if !ok || (key.GetLastUsedAt() != nil && key.GetLastUsedAt().AsTime().After(now.Add(-time.Minute))) {
		return nil
	}
	key.LastUsedAt = timestamppb.New(now)
	return nil
}

func (s *Store) RemoveServer(_ context.Context, workspaceID, serverID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, key := range s.keys {
		if key.GetWorkspaceId() == workspaceID {
			key.Grants = slices.DeleteFunc(key.Grants, func(g *agentsv1.MCPGatewayGrant) bool { return g.GetServerId() == serverID })
		}
	}
	return nil
}

// --- Calls -----------------------------------------------------------------

func (s *Store) RecordCall(_ context.Context, call *agentsv1.MCPGatewayCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.calls[call.GetId()]; taken {
		return fmt.Errorf("mcp gateway call %q already exists", call.GetId())
	}
	s.calls[call.GetId()] = mcpgateway.CleanCall(call)
	return nil
}

func matches(call *agentsv1.MCPGatewayCall, filter mcpgateway.CallFilter) bool {
	started := call.GetStartedAt().AsTime()
	return (filter.KeyID == "" || call.GetKeyId() == filter.KeyID) &&
		(filter.ServerID == "" || call.GetServerId() == filter.ServerID) &&
		(filter.Tool == "" || call.GetTool() == filter.Tool) &&
		(filter.Result == 0 || call.GetResult() == filter.Result) &&
		(filter.From.IsZero() || !started.Before(filter.From)) &&
		(filter.To.IsZero() || started.Before(filter.To))
}

func (s *Store) ListCalls(_ context.Context, workspaceID string, filter mcpgateway.CallFilter, pageSize int, pageToken string, now time.Time) ([]*agentsv1.MCPGatewayCall, string, error) {
	var before time.Time
	var beforeID string
	if pageToken != "" {
		var err error
		if before, beforeID, err = mcpgateway.DecodePageToken(pageToken); err != nil {
			return nil, "", err
		}
	}
	filter = mcpgateway.CleanFilter(filter)

	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*agentsv1.MCPGatewayCall, 0)
	for _, call := range s.calls {
		if call.GetWorkspaceId() != workspaceID || !call.GetExpiresAt().AsTime().After(now) || !matches(call, filter) {
			continue
		}
		if pageToken != "" && cmp.Or(call.GetStartedAt().AsTime().Compare(before), strings.Compare(call.GetId(), beforeID)) >= 0 {
			continue
		}
		out = append(out, clone(call))
	}
	slices.SortFunc(out, func(a, b *agentsv1.MCPGatewayCall) int {
		return cmp.Or(b.GetStartedAt().AsTime().Compare(a.GetStartedAt().AsTime()), strings.Compare(b.GetId(), a.GetId()))
	})
	if size := max(pageSize, 1); len(out) > size {
		out = out[:size]
		return out, mcpgateway.EncodePageToken(out[size-1]), nil
	}
	return out, "", nil
}
