package mongo

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	"go.orx.me/apps/butter/internal/repo/agentfile/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) agentfile.Repository {
		store := New(mongotest.New(t), agentfile.NewMemoryContentStore())
		if err := store.EnsureIndexes(t.Context()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return store
	})
}
