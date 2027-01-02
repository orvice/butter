package admission

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// KeyPrefix namespaces the running turns in Redis: one sorted set per workspace,
	// of their tokens by when they lapse.
	KeyPrefix = "butter:quota:runs:"
	// DefaultTTL is how long a place lasts without a renewal, and so how long the
	// places of a process that crashed are taken.
	DefaultTTL = 30 * time.Second
)

// Slots counts the running turns of each workspace, over all Pods.
type Slots interface {
	// Take takes a place for token unless others have most, and returns how many
	// they have. A negative most is no limit. It can be called again for the same
	// token: the Redis client does so by itself when a connection breaks.
	Take(ctx context.Context, workspaceID, token string, most int64) (ok bool, used int64, err error)
	// Renew keeps the place for another TTL, and takes it if it lapsed.
	Renew(ctx context.Context, workspaceID, token string) error
	Release(ctx context.Context, workspaceID, token string) error
	// Count returns how many places are taken. Workspaces without any are missing.
	Count(ctx context.Context, workspaceIDs []string) (map[string]int64, error)
	TTL() time.Duration
}

// --- In-process ----------------------------------------------------------------

// Memory counts the turns of this process, for the tests.
type Memory struct {
	ttl   time.Duration
	mu    sync.Mutex
	until map[string]map[string]time.Time // by workspace and token
}

var _ Slots = (*Memory)(nil)

func NewMemory(ttl time.Duration) *Memory {
	return &Memory{ttl: ttl, until: map[string]map[string]time.Time{}}
}

func (m *Memory) TTL() time.Duration { return m.ttl }

// current drops what has lapsed. Callers must hold m.mu.
func (m *Memory) current(workspaceID string) map[string]time.Time {
	taken := m.until[workspaceID]
	if taken == nil {
		taken = map[string]time.Time{}
		m.until[workspaceID] = taken
	}
	now := time.Now()
	for token, until := range taken {
		if !now.Before(until) {
			delete(taken, token)
		}
	}
	return taken
}

func (m *Memory) Take(_ context.Context, workspaceID, token string, most int64) (bool, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	taken := m.current(workspaceID)
	delete(taken, token)
	used := int64(len(taken))
	if most >= 0 && used >= most {
		return false, used, nil
	}
	taken[token] = time.Now().Add(m.ttl)
	return true, used, nil
}

func (m *Memory) Renew(_ context.Context, workspaceID, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.current(workspaceID)[token] = time.Now().Add(m.ttl)
	return nil
}

func (m *Memory) Release(_ context.Context, workspaceID, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.until[workspaceID], token)
	return nil
}

func (m *Memory) Count(_ context.Context, workspaceIDs []string) (map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]int64{}
	for _, id := range workspaceIDs {
		if n := len(m.current(id)); n > 0 {
			out[id] = int64(n)
		}
	}
	return out, nil
}

// --- Redis ---------------------------------------------------------------------

// Redis counts the turns of all Pods. It goes by the clock of the server, so those
// of the Pods do not have to agree.
type Redis struct {
	rdb    *redis.Client
	ttl    time.Duration
	prefix string
}

var _ Slots = (*Redis)(nil)

func NewRedis(rdb *redis.Client, ttl time.Duration) *Redis {
	return &Redis{rdb: rdb, ttl: ttl, prefix: KeyPrefix}
}

func (r *Redis) TTL() time.Duration { return r.ttl }

// now is the time of the server in milliseconds.
const now = `local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
`

// takeScript: KEYS[1] the set; ARGV token, TTL in milliseconds, most.
var takeScript = redis.NewScript(now + `
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now)
redis.call('ZREM', KEYS[1], ARGV[1])
local used = redis.call('ZCARD', KEYS[1])
local most = tonumber(ARGV[3])
if most >= 0 and used >= most then
	return {0, used}
end
redis.call('ZADD', KEYS[1], now + ARGV[2], ARGV[1])
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return {1, used}
`)

// renewScript: as takeScript, without most.
var renewScript = redis.NewScript(now + `
redis.call('ZADD', KEYS[1], now + ARGV[2], ARGV[1])
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return 1
`)

// countScript: KEYS the sets.
var countScript = redis.NewScript(now + `
local out = {}
for i, key in ipairs(KEYS) do
	out[i] = redis.call('ZCOUNT', key, '(' .. now, '+inf')
end
return out
`)

func (r *Redis) Take(ctx context.Context, workspaceID, token string, most int64) (bool, int64, error) {
	got, err := takeScript.Run(ctx, r.rdb, []string{r.prefix + workspaceID}, token, r.ttl.Milliseconds(), most).Int64Slice()
	if err != nil {
		return false, 0, fmt.Errorf("take a place for a run: %w", err)
	}
	if len(got) != 2 {
		return false, 0, fmt.Errorf("take a place for a run: unexpected answer %v", got)
	}
	return got[0] == 1, got[1], nil
}

func (r *Redis) Renew(ctx context.Context, workspaceID, token string) error {
	return renewScript.Run(ctx, r.rdb, []string{r.prefix + workspaceID}, token, r.ttl.Milliseconds()).Err()
}

func (r *Redis) Release(ctx context.Context, workspaceID, token string) error {
	return r.rdb.ZRem(ctx, r.prefix+workspaceID, token).Err()
}

// countBatch bounds how long one script keeps the server from others.
const countBatch = 500

func (r *Redis) Count(ctx context.Context, workspaceIDs []string) (map[string]int64, error) {
	out := map[string]int64{}
	for len(workspaceIDs) > 0 {
		batch := workspaceIDs[:min(countBatch, len(workspaceIDs))]
		workspaceIDs = workspaceIDs[len(batch):]
		keys := make([]string, len(batch))
		for i, id := range batch {
			keys[i] = r.prefix + id
		}
		counts, err := countScript.Run(ctx, r.rdb, keys).Int64Slice()
		if err != nil {
			return nil, fmt.Errorf("count runs: %w", err)
		}
		for i, n := range counts {
			if n > 0 {
				out[batch[i]] = n
			}
		}
	}
	return out, nil
}
