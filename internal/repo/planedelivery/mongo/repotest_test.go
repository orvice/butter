package mongo_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/planedelivery/mongo"
	"go.orx.me/apps/butter/internal/repo/planedelivery/repotest"
	plane "go.orx.me/apps/butter/internal/runtime/plane"
)

func TestMongoStoreConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) plane.DeliveryStore {
		store := mongo.New(mongotest.New(t))
		if err := store.EnsureIndexes(t.Context()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return store
	})
}
