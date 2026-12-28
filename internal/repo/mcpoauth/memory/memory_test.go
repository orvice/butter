package memory

import (
	"testing"

	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	"go.orx.me/apps/butter/internal/repo/mcpoauth/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) repo.Repository { return New() })
}
