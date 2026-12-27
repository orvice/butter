// Package redis implements oauthstate.Repository backed by Redis: an entry
// expires on its own, and consuming it deletes it in the same step.
package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"go.orx.me/apps/butter/internal/repo/oauthstate"
	"go.orx.me/apps/butter/internal/repo/redisonce"
)

const keyPrefix = "butter:oauth:state:"

// Store implements oauthstate.Repository.
type Store struct {
	entries *redisonce.Store[oauthstate.Entry]
}

var _ oauthstate.Repository = (*Store)(nil)

func New(rdb *goredis.Client) *Store {
	return &Store{entries: redisonce.New[oauthstate.Entry](rdb, keyPrefix)}
}

func (s *Store) EnsureIndexes(context.Context) error { return nil }

// Create stores the entry without its plaintext state.
func (s *Store) Create(ctx context.Context, entry *oauthstate.Entry) error {
	if entry == nil || entry.State == "" {
		return errors.New("oauth state entry invalid")
	}
	stored := *entry
	stored.State = ""
	if err := s.entries.Put(ctx, entry.State, stored, entry.ExpiresAt); err != nil {
		return fmt.Errorf("store oauth state: %w", err)
	}
	return nil
}

func (s *Store) Consume(ctx context.Context, key string, now time.Time) (*oauthstate.Entry, error) {
	entry, ok, err := s.entries.Take(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("consume oauth state: %w", err)
	}
	if !ok || !entry.ExpiresAt.After(now) {
		return nil, oauthstate.ErrNotFound
	}
	entry.State = key
	return &entry, nil
}
