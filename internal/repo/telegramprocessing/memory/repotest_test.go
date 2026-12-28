package memory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/telegramprocessing"
	"go.orx.me/apps/butter/internal/repo/telegramprocessing/memory"
	"go.orx.me/apps/butter/internal/repo/telegramprocessing/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) telegramprocessing.Repository { return memory.New() })
}
