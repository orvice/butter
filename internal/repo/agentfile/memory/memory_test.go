package memory

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/agentfile"
	"go.orx.me/apps/butter/internal/repo/agentfile/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) agentfile.Repository { return New() })
}
