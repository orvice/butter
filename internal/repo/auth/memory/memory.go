// Package memory implements auth.UserRepository in process memory.
package memory

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/auth"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type row struct {
	user         *agentsv1.User
	passwordHash string
}

func (r row) clone() *agentsv1.User { return proto.Clone(r.user).(*agentsv1.User) }

// Store implements auth.UserRepository.
type Store struct {
	mu   sync.RWMutex
	rows map[string]row
}

var _ auth.UserRepository = (*Store)(nil)

func New() *Store { return &Store{rows: map[string]row{}} }

func (s *Store) EnsureIndexes(context.Context) error { return nil }

func (s *Store) CountUsers(context.Context) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return int64(len(s.rows)), nil
}

func (s *Store) ListUsers(context.Context) ([]*agentsv1.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*agentsv1.User
	for _, r := range s.rows {
		out = append(out, r.clone())
	}
	slices.SortFunc(out, func(a, b *agentsv1.User) int {
		return cmp.Or(a.GetCreatedAt().AsTime().Compare(b.GetCreatedAt().AsTime()), strings.Compare(a.GetId(), b.GetId()))
	})
	return out, nil
}

func (s *Store) CreateUser(_ context.Context, user *agentsv1.User, passwordHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.rows[user.GetId()]; taken {
		return auth.ErrUserAlreadyExists
	}
	external := user.GetProvider() != "" || user.GetExternalId() != ""
	for _, r := range s.rows {
		if r.user.GetUsername() == user.GetUsername() ||
			(external && r.user.GetProvider() == user.GetProvider() && r.user.GetExternalId() == user.GetExternalId()) {
			return auth.ErrUserAlreadyExists
		}
	}
	s.rows[user.GetId()] = row{user: proto.Clone(user).(*agentsv1.User), passwordHash: passwordHash}
	return nil
}

func (s *Store) UpdateUserPassword(_ context.Context, id, passwordHash string, updatedAt time.Time) (*agentsv1.User, error) {
	return s.update(id, updatedAt, func(r *row) { r.passwordHash = passwordHash })
}

func (s *Store) UpdateUserProfile(_ context.Context, id, displayName string, avatarURL *string, updatedAt time.Time) (*agentsv1.User, error) {
	return s.update(id, updatedAt, func(r *row) {
		r.user.DisplayName = displayName
		if avatarURL != nil {
			r.user.AvatarUrl = *avatarURL
		}
	})
}

func (s *Store) SetUserDisabled(_ context.Context, id string, disabled bool, updatedAt time.Time) (*agentsv1.User, error) {
	return s.update(id, updatedAt, func(r *row) { r.user.Disabled = disabled })
}

func (s *Store) update(id string, updatedAt time.Time, change func(*row)) (*agentsv1.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rows[id]
	if !ok {
		return nil, auth.ErrUserNotFound
	}
	change(&r)
	r.user.UpdatedAt = timestamppb.New(updatedAt)
	s.rows[id] = r
	return r.clone(), nil
}

func (s *Store) FindUserByUsername(_ context.Context, username string) (*agentsv1.User, string, error) {
	return s.find(func(u *agentsv1.User) bool { return u.GetUsername() == username })
}

func (s *Store) FindUserByID(_ context.Context, id string) (*agentsv1.User, string, error) {
	return s.find(func(u *agentsv1.User) bool { return u.GetId() == id })
}

func (s *Store) FindUserByExternalID(_ context.Context, provider, externalID string) (*agentsv1.User, error) {
	if provider == "" || externalID == "" {
		return nil, auth.ErrUserNotFound
	}
	user, _, err := s.find(func(u *agentsv1.User) bool {
		return u.GetProvider() == provider && u.GetExternalId() == externalID
	})
	return user, err
}

func (s *Store) GetUser(ctx context.Context, id string) (*agentsv1.User, error) {
	user, _, err := s.FindUserByID(ctx, id)
	return user, err
}

func (s *Store) GetUsers(_ context.Context, ids []string) ([]*agentsv1.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*agentsv1.User
	for id, r := range s.rows {
		if slices.Contains(ids, id) {
			out = append(out, r.clone())
		}
	}
	return out, nil
}

func (s *Store) find(match func(*agentsv1.User) bool) (*agentsv1.User, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.rows {
		if match(r.user) {
			return r.clone(), r.passwordHash, nil
		}
	}
	return nil, "", auth.ErrUserNotFound
}
