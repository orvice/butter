package admission

import (
	"context"
	"fmt"
	"maps"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func redisSlots(t *testing.T, ttl time.Duration) *Redis {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR is required for the Redis slots")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	slots := NewRedis(rdb, ttl)
	slots.prefix = "butter:test:" + uuid.NewString() + ":"
	t.Cleanup(func() {
		ctx := context.Background()
		if keys, _ := rdb.Keys(ctx, slots.prefix+"*").Result(); len(keys) > 0 {
			_ = rdb.Del(ctx, keys...).Err()
		}
		_ = rdb.Close()
	})
	return slots
}

// Both kinds of slots keep to one contract.
func TestSlots(t *testing.T) {
	for name, factory := range map[string]func(t *testing.T, ttl time.Duration) Slots{
		"Memory": func(_ *testing.T, ttl time.Duration) Slots { return NewMemory(ttl) },
		"Redis":  func(t *testing.T, ttl time.Duration) Slots { return redisSlots(t, ttl) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Run("Contract", func(t *testing.T) { testSlots(t, factory(t, time.Minute)) })
			t.Run("Lapse", func(t *testing.T) { testLapse(t, factory(t, 300*time.Millisecond)) })
			t.Run("AtOnce", func(t *testing.T) { testAtOnce(t, factory(t, time.Minute)) })
		})
	}
}

func take(t *testing.T, s Slots, workspaceID, token string, most int64, wantOK bool, wantUsed int64) {
	t.Helper()
	ok, used, err := s.Take(t.Context(), workspaceID, token, most)
	if err != nil || ok != wantOK || used != wantUsed {
		t.Errorf("Take(%s, %s, %d) = %v, %d, %v, want %v, %d", workspaceID, token, most, ok, used, err, wantOK, wantUsed)
	}
}

func count(t *testing.T, s Slots, want map[string]int64, ids ...string) {
	t.Helper()
	if got, err := s.Count(t.Context(), ids); err != nil || !maps.Equal(got, want) {
		t.Errorf("Count(%v) = %v, %v, want %v", ids, got, err, want)
	}
}

func testSlots(t *testing.T, s Slots) {
	take(t, s, "a", "1", 2, true, 0)
	take(t, s, "a", "2", 2, true, 1)
	take(t, s, "a", "3", 2, false, 2)
	take(t, s, "b", "1", 1, true, 0) // another workspace
	take(t, s, "b", "1", 1, true, 0) // again, as the client does when it got no answer
	take(t, s, "a", "3", -1, true, 2)
	take(t, s, "a", "4", 0, false, 3)
	count(t, s, map[string]int64{"a": 3, "b": 1}, "a", "b", "c")
	count(t, s, map[string]int64{})
	for range 2 { // the second time there is nothing to release
		if err := s.Release(t.Context(), "a", "1"); err != nil {
			t.Error(err)
		}
	}
	take(t, s, "a", "4", 3, true, 2)
	if err := s.Renew(t.Context(), "c", "late"); err != nil { // never taken, as Redis was away
		t.Error(err)
	}
	count(t, s, map[string]int64{"a": 3, "c": 1}, "a", "c")
	many := []string{"a"}
	for i := range countBatch {
		many = append(many, fmt.Sprint("none", i))
	}
	count(t, s, map[string]int64{"a": 3, "b": 1}, append(many, "b")...)
}

func testLapse(t *testing.T, s Slots) {
	take(t, s, "a", "renewed", 2, true, 0)
	take(t, s, "a", "crashed", 2, true, 1)
	for deadline := time.Now().Add(s.TTL() + s.TTL()/3); time.Now().Before(deadline); time.Sleep(s.TTL() / 5) {
		if err := s.Renew(t.Context(), "a", "renewed"); err != nil {
			t.Fatal(err)
		}
	}
	count(t, s, map[string]int64{"a": 1}, "a")
	take(t, s, "a", "next", 2, true, 1)
}

func testAtOnce(t *testing.T, s Slots) {
	taken := make(chan bool)
	for i := range 20 {
		go func() {
			ok, _, err := s.Take(context.Background(), "a", fmt.Sprint(i), 5)
			if err != nil {
				t.Error(err)
			}
			taken <- ok
		}()
	}
	n := 0
	for range 20 {
		if <-taken {
			n++
		}
	}
	if n != 5 {
		t.Errorf("%d got a place, want 5", n)
	}
}
