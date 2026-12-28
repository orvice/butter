package memory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/linearprocessing"
	"go.orx.me/apps/butter/internal/repo/linearprocessing/memory"
	"go.orx.me/apps/butter/internal/repo/linearprocessing/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) linearprocessing.Repository { return memory.New() })
}
