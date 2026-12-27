// Package oncetest is the conformance suite the single-use state repositories
// share, whatever their backend.
package oncetest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Repository is the shape the state repositories have in common.
type Repository[E any] interface {
	EnsureIndexes(ctx context.Context) error
	Create(ctx context.Context, entry *E) error
	Consume(ctx context.Context, key string, now time.Time) (*E, error)
}

// Suite describes one repository's entries.
type Suite[E any] struct {
	ErrNotFound error
	Entry       func(key string, createdAt, expiresAt time.Time) *E
}

// Run executes the suite. Keys are random, so repo may be shared.
func (s Suite[E]) Run(t *testing.T, repo Repository[E]) {
	ctx := context.Background()
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	create := func(t *testing.T, expiresAt time.Time) (string, *E) {
		t.Helper()
		key := uuid.NewString()
		entry := s.Entry(key, now, expiresAt)
		if err := repo.Create(ctx, entry); err != nil {
			t.Fatalf("Create: %v", err)
		}
		return key, entry
	}
	notFound := func(t *testing.T, key string, at time.Time) {
		t.Helper()
		if _, err := repo.Consume(ctx, key, at); !errors.Is(err, s.ErrNotFound) {
			t.Fatalf("Consume err = %v, want %v", err, s.ErrNotFound)
		}
	}

	t.Run("ConsumeReturnsTheEntryOnce", func(t *testing.T) {
		key, want := create(t, now.Add(time.Minute))
		got, err := repo.Consume(ctx, key, now)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Consume = %+v, %v\nwant %+v", got, err, want)
		}
		notFound(t, key, now)
	})

	t.Run("UnknownKey", func(t *testing.T) {
		notFound(t, uuid.NewString(), now)
		notFound(t, "", now)
	})

	t.Run("ExpiredEntry", func(t *testing.T) {
		key, _ := create(t, now.Add(time.Minute))
		notFound(t, key, now.Add(time.Minute))
		key, _ = create(t, now.Add(-time.Second))
		notFound(t, key, now)
	})

	t.Run("OneConsumerWins", func(t *testing.T) {
		key, _ := create(t, now.Add(time.Minute))
		var won atomic.Int32
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if _, err := repo.Consume(ctx, key, now); err == nil {
					won.Add(1)
				}
			})
		}
		wg.Wait()
		if won.Load() != 1 {
			t.Fatalf("%d consumers got the entry, want 1", won.Load())
		}
	})
}

// Redis connects to the server REDIS_ADDR names, or skips the test.
func Redis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set; skipping redis integration test")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { _ = rdb.Close() })
	if err := rdb.Ping(t.Context()).Err(); err != nil {
		t.Fatalf("ping redis: %v", err)
	}
	return rdb
}

// Mongo returns a throwaway database on the server BUTTER_TEST_MONGO_URI
// names, or skips the test.
func Mongo(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("BUTTER_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("BUTTER_TEST_MONGO_URI not set; skipping mongo integration test")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetTimeout(10 * time.Second))
	if err != nil {
		t.Fatalf("connect mongo: %v", err)
	}
	db := client.Database(fmt.Sprintf("butter_once_test_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	return db
}
