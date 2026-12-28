package mongo

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	"go.orx.me/apps/butter/internal/repo/telegram/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) telegramrepo.Repository {
		store := New(mongotest.New(t))
		if err := store.EnsureIndexes(t.Context()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return store
	})
}
