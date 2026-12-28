package memory

import (
	"testing"

	agentcontentrepo "go.orx.me/apps/butter/internal/repo/agentcontent"
	"go.orx.me/apps/butter/internal/repo/agentcontent/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) agentcontentrepo.Repository { return New() })
}
