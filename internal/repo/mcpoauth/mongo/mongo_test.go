package mongo

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	"go.orx.me/apps/butter/internal/repo/mcpoauth/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repo.Repository {
		store := New(mongotest.New(t))
		if err := store.EnsureIndexes(t.Context()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return store
	})
}
