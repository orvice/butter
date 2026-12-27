package linearstate_test

import (
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/linearstate"
	"go.orx.me/apps/butter/internal/repo/linearstate/memory"
	"go.orx.me/apps/butter/internal/repo/linearstate/mongo"
	"go.orx.me/apps/butter/internal/repo/linearstate/redis"
	"go.orx.me/apps/butter/internal/repo/redisonce/oncetest"
)

func TestRepositoryConformance(t *testing.T) {
	suite := oncetest.Suite[linearstate.Entry]{
		ErrNotFound: linearstate.ErrNotFound,
		Entry: func(key string, createdAt, expiresAt time.Time) *linearstate.Entry {
			return &linearstate.Entry{State: key, WorkspaceID: "w", AppID: "a", UserID: "u", RedirectURI: "https://butter.example/cb", ReturnURL: "/linear", CreatedAt: createdAt, ExpiresAt: expiresAt}
		},
	}
	t.Run("memory", func(t *testing.T) { suite.Run(t, memory.New()) })
	t.Run("redis", func(t *testing.T) { suite.Run(t, redis.New(oncetest.Redis(t))) })
	t.Run("mongo", func(t *testing.T) { suite.Run(t, mongo.New(mongotest.New(t))) })
}
