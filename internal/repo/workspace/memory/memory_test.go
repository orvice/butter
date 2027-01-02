package memory_test

import (
	"testing"
	"time"

	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/repo/workspace/memory"
	"go.orx.me/apps/butter/internal/repo/workspace/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) workspacerepo.Repository { return memory.New() })
}

func TestMemoryLimits(t *testing.T) {
	repotest.RunLimits(t, func(*testing.T) repotest.Limited {
		store, limits := memory.New(), quotamemory.New()
		store.SetLimits(limits)
		return repotest.Limited{Repo: store, Limits: limits, Age: func(_ *testing.T, by time.Duration) { store.AgeDeletions(by) }}
	})
}
