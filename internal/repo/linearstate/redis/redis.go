// Package redis implements linearstate.Repository backed by Redis: an entry
// expires on its own, and consuming it deletes it in the same step.
package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"go.orx.me/apps/butter/internal/repo/linearstate"
	"go.orx.me/apps/butter/internal/repo/redisonce"
)

const keyPrefix = "butter:linear:install:"

// Store implements linearstate.Repository.
type Store struct {
	entries *redisonce.Store[linearstate.Entry]
}

var _ linearstate.Repository = (*Store)(nil)

func New(rdb *goredis.Client) *Store {
	return &Store{entries: redisonce.New[linearstate.Entry](rdb, keyPrefix)}
}

func (s *Store) EnsureIndexes(context.Context) error { return nil }

// Create stores the entry without its plaintext state.
func (s *Store) Create(ctx context.Context, entry *linearstate.Entry) error {
	if entry == nil || entry.State == "" {
		return errors.New("linear install state entry invalid")
	}
	stored := *entry
	stored.State = ""
	if err := s.entries.Put(ctx, entry.State, stored, entry.ExpiresAt); err != nil {
		return fmt.Errorf("store linear install state: %w", err)
	}
	return nil
}

func (s *Store) Consume(ctx context.Context, key string, now time.Time) (*linearstate.Entry, error) {
	entry, ok, err := s.entries.Take(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("consume linear install state: %w", err)
	}
	if !ok || !entry.ExpiresAt.After(now) {
		return nil, linearstate.ErrNotFound
	}
	entry.State = key
	return &entry, nil
}
