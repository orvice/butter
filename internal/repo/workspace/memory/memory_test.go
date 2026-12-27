package memory_test

import (
	"testing"

	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/repo/workspace/memory"
	"go.orx.me/apps/butter/internal/repo/workspace/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) workspacerepo.Repository { return memory.New() })
}
