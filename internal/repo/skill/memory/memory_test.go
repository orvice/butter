package memory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	skillmemory "go.orx.me/apps/butter/internal/repo/skill/memory"
	"go.orx.me/apps/butter/internal/repo/skill/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) skillrepo.Repository {
		return skillmemory.New()
	})
}

func TestStorage(t *testing.T) {
	repotest.RunStorage(t, func(*testing.T) (skillrepo.Repository, quota.Repository) {
		store, limits := skillmemory.New(), quotamemory.New()
		store.SetStorage(limits)
		return store, limits
	})
}
