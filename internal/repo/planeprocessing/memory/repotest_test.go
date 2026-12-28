package memory_test

import (
	"testing"

	planeprocessing "go.orx.me/apps/butter/internal/repo/planeprocessing"
	"go.orx.me/apps/butter/internal/repo/planeprocessing/memory"
	"go.orx.me/apps/butter/internal/repo/planeprocessing/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) planeprocessing.RuntimeRepository { return memory.New() })
}
