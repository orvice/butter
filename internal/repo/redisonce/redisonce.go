// Package redisonce keeps short-lived, single-use entries in Redis: written
// once with a TTL, then read and deleted in one step. The OAuth and install
// state repositories are built on it.
package redisonce

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrExists reports that the key already holds an entry.
var ErrExists = errors.New("entry already exists")

// Store keeps entries of type E under prefix.
type Store[E any] struct {
	rdb    *redis.Client
	prefix string
}

func New[E any](rdb *redis.Client, prefix string) *Store[E] {
	return &Store[E]{rdb: rdb, prefix: prefix}
}

// key hides the caller's key: it can be a secret, such as an OAuth state.
func (s *Store[E]) key(key string) string {
	sum := sha256.Sum256([]byte(key))
	return s.prefix + hex.EncodeToString(sum[:])
}

// Put stores entry until expiresAt, or returns ErrExists. An entry that has
// already expired is not stored.
func (s *Store[E]) Put(ctx context.Context, key string, entry E, expiresAt time.Time) error {
	ttl := time.Until(expiresAt)
	if ttl < time.Millisecond {
		return nil
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("encode entry: %w", err)
	}
	stored, err := s.rdb.SetNX(ctx, s.key(key), data, ttl).Result()
	if err != nil {
		return err
	}
	if !stored {
		return ErrExists
	}
	return nil
}

// Take returns the entry and deletes it. ok is false when there is none.
func (s *Store[E]) Take(ctx context.Context, key string) (entry E, ok bool, err error) {
	data, err := s.rdb.GetDel(ctx, s.key(key)).Bytes()
	if errors.Is(err, redis.Nil) {
		return entry, false, nil
	}
	if err != nil {
		return entry, false, err
	}
	if err := json.Unmarshal(data, &entry); err != nil {
		return entry, false, fmt.Errorf("decode entry: %w", err)
	}
	return entry, true, nil
}
