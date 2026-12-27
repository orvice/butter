// Package redis implements planestate.Repository backed by Redis: an entry
// expires on its own, and consuming it deletes it in the same step.
package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"go.orx.me/apps/butter/internal/repo/planestate"
	"go.orx.me/apps/butter/internal/repo/redisonce"
)

const keyPrefix = "butter:plane:install:"

// Store implements planestate.Repository.
type Store struct {
	entries *redisonce.Store[planestate.Entry]
}

var _ planestate.Repository = (*Store)(nil)

func New(rdb *goredis.Client) *Store {
	return &Store{entries: redisonce.New[planestate.Entry](rdb, keyPrefix)}
}

func (s *Store) EnsureIndexes(context.Context) error { return nil }

// Create stores the entry without its plaintext state.
func (s *Store) Create(ctx context.Context, entry *planestate.Entry) error {
	if entry == nil || entry.State == "" {
		return errors.New("plane install state entry invalid")
	}
	stored := *entry
	stored.State = ""
	if err := s.entries.Put(ctx, entry.State, stored, entry.ExpiresAt); err != nil {
		return fmt.Errorf("store plane install state: %w", err)
	}
	return nil
}

func (s *Store) Consume(ctx context.Context, key string, now time.Time) (*planestate.Entry, error) {
	entry, ok, err := s.entries.Take(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("consume plane install state: %w", err)
	}
	if !ok || !entry.ExpiresAt.After(now) {
		return nil, planestate.ErrNotFound
	}
	entry.State = key
	return &entry, nil
}
