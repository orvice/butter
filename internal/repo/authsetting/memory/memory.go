// Package memory implements authsetting.Repository in process memory.
package memory

import (
	"context"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/authsetting"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements authsetting.Repository in memory.
type Store struct {
	mu       sync.RWMutex
	settings *agentsv1.AuthSettings
}

var _ authsetting.Repository = (*Store)(nil)

func New() *Store { return &Store{settings: &agentsv1.AuthSettings{}} }

func (s *Store) Get(context.Context) (*agentsv1.AuthSettings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return proto.Clone(s.settings).(*agentsv1.AuthSettings), nil
}

func (s *Store) Put(_ context.Context, settings *agentsv1.AuthSettings) (*agentsv1.AuthSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = proto.Clone(settings).(*agentsv1.AuthSettings)
	s.settings.UpdatedAt = timestamppb.New(time.Now().UTC())
	return proto.Clone(s.settings).(*agentsv1.AuthSettings), nil
}
