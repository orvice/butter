package memory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/apitoken"
	"go.orx.me/apps/butter/internal/repo/apitoken/memory"
	"go.orx.me/apps/butter/internal/repo/apitoken/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) apitoken.Repository { return memory.New() })
}
