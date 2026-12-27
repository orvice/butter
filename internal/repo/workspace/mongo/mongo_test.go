package mongo_test

import (
	"context"
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/repo/workspace/mongo"
	"go.orx.me/apps/butter/internal/repo/workspace/repotest"
)

func TestMongoRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) workspacerepo.Repository {
		repo := mongo.New(mongotest.New(t))
		if err := repo.EnsureIndexes(context.Background()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return repo
	})
}
