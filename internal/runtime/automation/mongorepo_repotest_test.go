package automation_test

import (
	"context"
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/automation/repotest"
)

func TestMongoReposConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repotest.Repos {
		db := mongotest.New(t)
		defs := automation.NewMongoDefinitionRepo(db)
		runs := automation.NewMongoRunRepo(db)
		steps := automation.NewMongoStepRunRepo(db)
		for name, store := range map[string]interface{ EnsureIndexes(ctx context.Context) error }{
			"definitions": defs, "runs": runs, "step runs": steps,
		} {
			if err := store.EnsureIndexes(t.Context()); err != nil {
				t.Fatalf("%s indexes: %v", name, err)
			}
		}
		return repotest.Repos{Definitions: defs, Runs: runs, StepRuns: steps}
	})
}
