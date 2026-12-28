package planprogressmongo_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/planeprogress"
	planprogressmongo "go.orx.me/apps/butter/internal/repo/planeprogress/mongo"
	"go.orx.me/apps/butter/internal/repo/planeprogress/repotest"
)

func TestMongoRepositoryConformance(t *testing.T) {
	repotest.RunWith(t, func(t *testing.T) planeprogress.Repository {
		store := planprogressmongo.New(mongotest.New(t))
		if err := store.EnsureIndexes(t.Context()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return store
	}, repotest.Options{StaleReportsMayDuplicate: true})
}
