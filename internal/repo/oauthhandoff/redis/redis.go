// Package redis implements oauthhandoff.Repository backed by Redis: an entry
// expires on its own, and consuming it deletes it in the same step.
package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"go.orx.me/apps/butter/internal/repo/oauthhandoff"
	"go.orx.me/apps/butter/internal/repo/redisonce"
)

const keyPrefix = "butter:oauth:handoff:"

// Store implements oauthhandoff.Repository.
type Store struct {
	entries *redisonce.Store[oauthhandoff.Entry]
}

var _ oauthhandoff.Repository = (*Store)(nil)

func New(rdb *goredis.Client) *Store {
	return &Store{entries: redisonce.New[oauthhandoff.Entry](rdb, keyPrefix)}
}

func (s *Store) EnsureIndexes(context.Context) error { return nil }

// Create stores the entry. It holds the code only as a hash.
func (s *Store) Create(ctx context.Context, entry *oauthhandoff.Entry) error {
	if entry == nil || entry.CodeHash == "" {
		return errors.New("oauth handoff entry invalid")
	}
	if err := s.entries.Put(ctx, entry.CodeHash, *entry, entry.ExpiresAt); err != nil {
		return fmt.Errorf("store oauth handoff: %w", err)
	}
	return nil
}

func (s *Store) Consume(ctx context.Context, key string, now time.Time) (*oauthhandoff.Entry, error) {
	entry, ok, err := s.entries.Take(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("consume oauth handoff: %w", err)
	}
	if !ok || !entry.ExpiresAt.After(now) {
		return nil, oauthhandoff.ErrNotFound
	}
	return &entry, nil
}
