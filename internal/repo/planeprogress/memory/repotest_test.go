package planprogressmemory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/planeprogress"
	planprogressmemory "go.orx.me/apps/butter/internal/repo/planeprogress/memory"
	"go.orx.me/apps/butter/internal/repo/planeprogress/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.RunWith(t, func(*testing.T) planeprogress.Repository { return planprogressmemory.New() },
		repotest.Options{KeysCollideAcrossWorkspaces: true})
}
