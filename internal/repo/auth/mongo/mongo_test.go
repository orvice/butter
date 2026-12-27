package mongo_test

import (
	"context"
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/auth/mongo"
	"go.orx.me/apps/butter/internal/repo/auth/repotest"
)

func TestMongoRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) auth.UserRepository {
		repo := mongo.New(mongotest.New(t))
		if err := repo.EnsureIndexes(context.Background()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return repo
	})
}
