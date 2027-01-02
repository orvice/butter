package memory

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/agentfile"
	"go.orx.me/apps/butter/internal/repo/agentfile/repotest"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) agentfile.Repository { return New() })
}

func TestStorage(t *testing.T) {
	repotest.RunStorage(t, func(*testing.T) (agentfile.Repository, quota.Repository) {
		store, limits := New(), quotamemory.New()
		store.SetStorage(limits)
		return store, limits
	})
}
