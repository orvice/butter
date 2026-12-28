package automation_test

import (
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/runtime/automation"
	automationpostgres "go.orx.me/apps/butter/internal/runtime/automation/postgres"
	"go.orx.me/apps/butter/internal/runtime/automation/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestConformance(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		repotest.Run(t, func(*testing.T) repotest.Repos {
			return repotest.Repos{Definitions: automation.NewMemoryDefinitionRepo(), Runs: automation.NewMemoryRunRepo(), Steps: automation.NewMemoryStepRunRepo()}
		})
	})
	t.Run("mongo", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) repotest.Repos {
			db := mongotest.New(t)
			r := repotest.Repos{Definitions: automation.NewMongoDefinitionRepo(db), Runs: automation.NewMongoRunRepo(db), Steps: automation.NewMongoStepRunRepo(db)}
			if err := errors.Join(r.Definitions.EnsureIndexes(t.Context()), r.Runs.EnsureIndexes(t.Context()), r.Steps.EnsureIndexes(t.Context())); err != nil {
				t.Fatalf("EnsureIndexes: %v", err)
			}
			return r
		})
	})
	t.Run("postgres", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) repotest.Repos {
			client, _ := pgtest.New(t)
			return repotest.Repos{Definitions: automationpostgres.NewDefinitionRepo(client), Runs: automationpostgres.NewRunRepo(client), Steps: automationpostgres.NewStepRunRepo(client)}
		})
	})
}

func TestPostgresRetention(t *testing.T) {
	client, db := pgtest.New(t)
	runs, steps := automationpostgres.NewRunRepo(client), automationpostgres.NewStepRunRepo(client)
	old := timestamppb.New(time.Now().Add(-automation.RunRetention - time.Hour))
	recent := timestamppb.New(time.Now().Add(-automation.RunRetention + time.Hour))
	for id, run := range map[string]*agentsv1.AutomationRun{
		"ended":          {FinishedAt: old},
		"ended lately":   {FinishedAt: recent},
		"still waiting":  {Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT},
		"resumed lately": {FinishedAt: old},
	} {
		run.Id, run.WorkspaceId, run.StartedAt = id, "ws", old
		if err := runs.Save(t.Context(), run); err != nil {
			t.Fatal(err)
		}
		if id == "resumed lately" {
			run.FinishedAt = nil
			if err := runs.Save(t.Context(), run); err != nil {
				t.Fatal(err)
			}
		}
		// Steps go with their run, whether they ended or not.
		for _, step := range []*agentsv1.AutomationStepRun{{Id: id + " 1", FinishedAt: old}, {Id: id + " 2"}} {
			step.WorkspaceId, step.RunId = "ws", id
			if err := steps.Save(t.Context(), step); err != nil {
				t.Fatal(err)
			}
		}
	}
	if ran, err := postgres.NewJanitor(db, automationpostgres.CleanupTasks()...).RunOnce(t.Context()); err != nil || !ran {
		t.Fatalf("RunOnce = %v, %v", ran, err)
	}
	for id, want := range map[string]int{"ended": 0, "ended lately": 2, "still waiting": 2, "resumed lately": 2} {
		_, err := runs.Get(t.Context(), "ws", id)
		if (err == nil) != (want > 0) {
			t.Errorf("%s: Get: %v", id, err)
		}
		if left, err := steps.ListByRun(t.Context(), "ws", id); err != nil || len(left) != want {
			t.Errorf("%s: %d steps left, %v, want %d", id, len(left), err, want)
		}
	}
	if err := steps.Save(t.Context(), &agentsv1.AutomationStepRun{Id: "late", WorkspaceId: "ws", RunId: "ended"}); !errors.Is(err, automation.ErrRunNotFound) {
		t.Errorf("a step without a run: %v, want ErrRunNotFound", err)
	}
}
