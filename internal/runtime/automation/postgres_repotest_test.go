package automation_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/automation/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestPostgresReposConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repotest.Repos {
		client, _ := pgtest.New(t)
		return repotest.Repos{
			Definitions: automation.NewPostgresDefinitionStore(client),
			Runs:        automation.NewPostgresRunStore(client),
			StepRuns:    automation.NewPostgresStepRunStore(client),
		}
	})
}

// Many writers racing one definition: exactly one wins each version, so no
// update is silently lost.
func TestConcurrentUpdatesProduceOneWinnerPerVersion(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	stores := []*automation.DefinitionStore{
		automation.NewPostgresDefinitionStore(client),
		automation.NewPostgresDefinitionStore(client),
	}
	if err := stores[0].Create(ctx, &agentsv1.Automation{WorkspaceId: "ws-a", Name: "daily", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	current, version, err := stores[0].GetVersioned(ctx, "ws-a", "daily")
	if err != nil {
		t.Fatal(err)
	}

	const writers = 12
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		conflicts int
		failures  []string
	)
	start := make(chan struct{})
	for i := range writers {
		wg.Go(func() {
			<-start
			next := proto.Clone(current).(*agentsv1.Automation)
			next.Enabled = i%2 == 0
			_, err := stores[i%len(stores)].UpdateIfVersion(ctx, next, version)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, automation.ErrAutomationVersionConflict):
				conflicts++
			case err != nil:
				failures = append(failures, err.Error())
			}
		})
	}
	close(start)
	wg.Wait()

	if conflicts != writers-1 || len(failures) != 0 {
		t.Fatalf("%d conflicts, %d other failures %v; want exactly one winner", conflicts, len(failures), failures)
	}
}

// Retention deletes finished runs and their step runs, and never an unfinished
// one — however long it has been waiting for a person.
func TestRetentionSparesUnfinishedRuns(t *testing.T) {
	ctx := t.Context()
	client, db := pgtest.New(t)
	runs := automation.NewPostgresRunStore(client)
	steps := automation.NewPostgresStepRunStore(client)
	base := time.Now().UTC()
	for _, run := range []*agentsv1.AutomationRun{
		{Id: "ended", WorkspaceId: "ws-a", AutomationName: "daily",
			Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED,
			StartedAt: timestamppb.New(base), FinishedAt: timestamppb.New(base)},
		{Id: "running", WorkspaceId: "ws-a", AutomationName: "daily",
			Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING, StartedAt: timestamppb.New(base)},
		{Id: "waiting", WorkspaceId: "ws-a", AutomationName: "approval",
			Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT, StartedAt: timestamppb.New(base)},
	} {
		if err := runs.Save(ctx, run); err != nil {
			t.Fatalf("Save(%s): %v", run.GetId(), err)
		}
	}
	for _, stepRun := range []*agentsv1.AutomationStepRun{
		{Id: "ended-step", WorkspaceId: "ws-a", RunId: "ended", Status: agentsv1.AutomationStepRunStatus_AUTOMATION_STEP_RUN_STATUS_SUCCEEDED,
			StartedAt: timestamppb.New(base), FinishedAt: timestamppb.New(base)},
		{Id: "waiting-step", WorkspaceId: "ws-a", RunId: "waiting", Status: agentsv1.AutomationStepRunStatus_AUTOMATION_STEP_RUN_STATUS_RUNNING,
			StartedAt: timestamppb.New(base)},
	} {
		if err := steps.Save(ctx, stepRun); err != nil {
			t.Fatalf("Save(%s): %v", stepRun.GetId(), err)
		}
	}
	// Everything is older than the retention window.
	if _, err := db.Exec(`UPDATE automation_runs SET started_at = now() - interval '31 days'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE automation_runs SET finished_at = now() - interval '31 days' WHERE finished_at IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE automation_step_runs SET finished_at = now() - interval '31 days' WHERE finished_at IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := pgplumbing.NewJanitor(db, automation.CleanupTasks()...).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := db.QueryRow(`SELECT string_agg(id, ' ' ORDER BY id) FROM automation_runs`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != "running waiting" {
		t.Fatalf("runs left = %q, want %q", left, "running waiting")
	}
	if err := db.QueryRow(`SELECT string_agg(id, ' ' ORDER BY id) FROM automation_step_runs`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != "waiting-step" {
		t.Fatalf("step runs left = %q, want %q", left, "waiting-step")
	}
}
