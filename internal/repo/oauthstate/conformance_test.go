package oauthstate_test

import (
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/oauthstate"
	"go.orx.me/apps/butter/internal/repo/oauthstate/memory"
	"go.orx.me/apps/butter/internal/repo/oauthstate/mongo"
	"go.orx.me/apps/butter/internal/repo/oauthstate/redis"
	"go.orx.me/apps/butter/internal/repo/redisonce/oncetest"
)

func TestRepositoryConformance(t *testing.T) {
	suite := oncetest.Suite[oauthstate.Entry]{
		ErrNotFound: oauthstate.ErrNotFound,
		Entry: func(key string, createdAt, expiresAt time.Time) *oauthstate.Entry {
			return &oauthstate.Entry{State: key, Provider: "github", RedirectURI: "https://butter.example/cb", NativeReturnURI: "app:/cb", CodeChallenge: "c", CreatedAt: createdAt, ExpiresAt: expiresAt}
		},
	}
	t.Run("memory", func(t *testing.T) { suite.Run(t, memory.New()) })
	t.Run("redis", func(t *testing.T) { suite.Run(t, redis.New(oncetest.Redis(t))) })
	t.Run("mongo", func(t *testing.T) { suite.Run(t, mongo.New(mongotest.New(t))) })
}
