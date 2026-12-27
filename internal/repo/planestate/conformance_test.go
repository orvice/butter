package planestate_test

import (
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/planestate"
	"go.orx.me/apps/butter/internal/repo/planestate/memory"
	"go.orx.me/apps/butter/internal/repo/planestate/mongo"
	"go.orx.me/apps/butter/internal/repo/planestate/redis"
	"go.orx.me/apps/butter/internal/repo/redisonce/oncetest"
)

func TestRepositoryConformance(t *testing.T) {
	suite := oncetest.Suite[planestate.Entry]{
		ErrNotFound: planestate.ErrNotFound,
		Entry: func(key string, createdAt, expiresAt time.Time) *planestate.Entry {
			return &planestate.Entry{State: key, WorkspaceID: "w", AppID: "a", ClientID: "c", UserID: "u", RedirectURI: "https://butter.example/cb", ReturnURL: "/plane", CreatedAt: createdAt, ExpiresAt: expiresAt}
		},
	}
	t.Run("memory", func(t *testing.T) { suite.Run(t, memory.New()) })
	t.Run("redis", func(t *testing.T) { suite.Run(t, redis.New(oncetest.Redis(t))) })
	t.Run("mongo", func(t *testing.T) { suite.Run(t, mongo.New(mongotest.New(t))) })
}
