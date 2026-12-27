package memory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/auth"
	authmemory "go.orx.me/apps/butter/internal/repo/auth/memory"
	"go.orx.me/apps/butter/internal/repo/auth/repotest"
)

func TestUserRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) auth.UserRepository { return authmemory.New() })
}
