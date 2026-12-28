package mongo

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	agentcontentrepo "go.orx.me/apps/butter/internal/repo/agentcontent"
	"go.orx.me/apps/butter/internal/repo/agentcontent/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) agentcontentrepo.Repository {
		store := New(mongotest.New(t))
		if err := store.EnsureIndexes(t.Context()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return store
	})
}
