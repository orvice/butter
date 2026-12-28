package memory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/agentop"
	"go.orx.me/apps/butter/internal/repo/agentop/memory"
	"go.orx.me/apps/butter/internal/repo/agentop/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) agentop.Repository { return memory.New() })
}
