// Package memory implements loginprovider.Repository in process memory.
package memory

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/loginprovider"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements loginprovider.Repository in memory.
type Store struct {
	mu      sync.RWMutex
	entries map[string]loginprovider.Stored
}

var _ loginprovider.Repository = (*Store)(nil)

func New() *Store { return &Store{entries: map[string]loginprovider.Stored{}} }

func (s *Store) List(context.Context) ([]loginprovider.Stored, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]loginprovider.Stored, 0, len(s.entries))
	for _, name := range slices.Sorted(maps.Keys(s.entries)) {
		entry := s.entries[name]
		entry.Provider = proto.Clone(entry.Provider).(*agentsv1.LoginProvider)
		out = append(out, entry)
	}
	return out, nil
}

func (s *Store) Put(_ context.Context, provider *agentsv1.LoginProvider, secret loginprovider.Secret) (*agentsv1.LoginProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored := proto.Clone(provider).(*agentsv1.LoginProvider)
	stored.UpdatedAt = timestamppb.New(time.Now().UTC())
	loginprovider.Derive(stored, secret)
	s.entries[stored.GetName()] = loginprovider.Stored{Provider: stored, Secret: secret}
	return proto.Clone(stored).(*agentsv1.LoginProvider), nil
}

func (s *Store) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[name]; !ok {
		return fmt.Errorf("login provider %q: %w", name, loginprovider.ErrNotFound)
	}
	delete(s.entries, name)
	return nil
}
