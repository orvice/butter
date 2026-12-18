package memory

import (
	"testing"

	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	"go.orx.me/apps/butter/internal/repo/bark/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) barkrepo.Repository { return New() })
}
