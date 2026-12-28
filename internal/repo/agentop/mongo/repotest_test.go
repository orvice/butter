package mongo_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/agentop"
	"go.orx.me/apps/butter/internal/repo/agentop/mongo"
	"go.orx.me/apps/butter/internal/repo/agentop/repotest"
)

func TestMongoRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) agentop.Repository {
		store := mongo.New(mongotest.New(t))
		if err := store.EnsureIndexes(t.Context()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return store
	})
}
