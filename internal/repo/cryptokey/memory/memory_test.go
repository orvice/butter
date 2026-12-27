package memory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/cryptokey"
	"go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	"go.orx.me/apps/butter/internal/repo/cryptokey/repotest"
)

func TestMemoryRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) cryptokey.Repository { return memory.New() })
}
