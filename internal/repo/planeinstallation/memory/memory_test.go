package memory

import (
	"testing"

	repo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	"go.orx.me/apps/butter/internal/repo/planeinstallation/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) repo.Repository { return New() })
}
