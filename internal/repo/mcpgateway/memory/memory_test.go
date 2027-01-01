package memory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/mcpgateway/memory"
	"go.orx.me/apps/butter/internal/repo/mcpgateway/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) repotest.Repository { return memory.New() })
}
