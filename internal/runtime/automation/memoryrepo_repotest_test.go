package automation_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/automation/repotest"
)

func TestMemoryReposConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) repotest.Repos {
		return repotest.Repos{
			Definitions: automation.NewMemoryDefinitionRepo(),
			Runs:        automation.NewMemoryRunRepo(),
			StepRuns:    automation.NewMemoryStepRunRepo(),
		}
	})
}
