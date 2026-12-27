package oauthhandoff_test

import (
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/oauthhandoff"
	"go.orx.me/apps/butter/internal/repo/oauthhandoff/memory"
	"go.orx.me/apps/butter/internal/repo/oauthhandoff/mongo"
	"go.orx.me/apps/butter/internal/repo/oauthhandoff/redis"
	"go.orx.me/apps/butter/internal/repo/redisonce/oncetest"
)

func TestRepositoryConformance(t *testing.T) {
	suite := oncetest.Suite[oauthhandoff.Entry]{
		ErrNotFound: oauthhandoff.ErrNotFound,
		Entry: func(key string, createdAt, expiresAt time.Time) *oauthhandoff.Entry {
			return &oauthhandoff.Entry{CodeHash: key, Provider: "github", State: "s", UserID: "u", CodeChallenge: "c", CreatedAt: createdAt, ExpiresAt: expiresAt}
		},
	}
	t.Run("memory", func(t *testing.T) { suite.Run(t, memory.New()) })
	t.Run("redis", func(t *testing.T) { suite.Run(t, redis.New(oncetest.Redis(t))) })
	t.Run("mongo", func(t *testing.T) { suite.Run(t, mongo.New(mongotest.New(t))) })
}
