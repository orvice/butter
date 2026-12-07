package redislease

import (
	"context"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Claimer remembers one-shot claims: the first caller to Claim a key wins and
// every later caller for that key loses until the key's TTL lapses. It makes
// work that every Pod could trigger (a scheduled fire) run exactly once.
type Claimer struct {
	rdb *redis.Client
}

// NewClaimer returns a Redis-backed claimer, or nil without Redis.
func NewClaimer(rdb *redis.Client) *Claimer {
	if rdb == nil {
		return nil
	}
	return &Claimer{rdb: rdb}
}

// Claim reports whether the caller is the first to claim key.
func (c *Claimer) Claim(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return c.rdb.SetNX(ctx, key, "1", ttl).Result()
}

// MemoryClaimer is the single-process claimer for deployments and tests
// without Redis.
type MemoryClaimer struct {
	mu     sync.Mutex
	claims map[string]time.Time
}

func NewMemoryClaimer() *MemoryClaimer {
	return &MemoryClaimer{claims: make(map[string]time.Time)}
}

func (c *MemoryClaimer) Claim(_ context.Context, key string, ttl time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, expires := range c.claims {
		if now.After(expires) {
			delete(c.claims, k)
		}
	}
	if _, held := c.claims[key]; held {
		return false, nil
	}
	c.claims[key] = now.Add(ttl)
	return true, nil
}
