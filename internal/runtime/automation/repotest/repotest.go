// Package repotest is a conformance suite every automation DefinitionRepo,
// RunRepo and StepRunRepo implementation must pass.
package repotest

import (
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/runtime/automation"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Repos is one set of stores over a single database.
type Repos struct {
	Definitions automation.DefinitionRepo
	Runs        automation.RunRepo
	StepRuns    automation.StepRunRepo
}

// Factory builds a fresh, empty set of stores per test.
type Factory func(t *testing.T) Repos

func definition(workspaceID, name string) *agentsv1.Automation {
	return &agentsv1.Automation{
		WorkspaceId: workspaceID,
		Name:        name,
		Enabled:     true,
		Trigger:     &agentsv1.AutomationTrigger{Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE},
	}
}

// Run exercises the conformance suite.
func Run(t *testing.T, factory Factory) {
	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("DefinitionsAreWorkspaceScopedAndNamed", func(t *testing.T) {
		repos := factory(t)
		ctx := t.Context()
		for _, a := range []*agentsv1.Automation{
			definition("ws-a", "daily"),
			definition("ws-a", "weekly"),
			definition("ws-b", "daily"),
		} {
			if err := repos.Definitions.Create(ctx, a); err != nil {
				t.Fatalf("Create(%s/%s): %v", a.GetWorkspaceId(), a.GetName(), err)
			}
		}
		if err := repos.Definitions.Create(ctx, definition("ws-a", "daily")); !errors.Is(err, automation.ErrAutomationAlreadyExists) {
			t.Fatalf("duplicate Create = %v, want ErrAutomationAlreadyExists", err)
		}
		list, err := repos.Definitions.List(ctx, "ws-a")
		if err != nil || len(list) != 2 || list[0].GetName() != "daily" || list[1].GetName() != "weekly" {
			t.Fatalf("List = %v, %v; want [daily weekly]", names(list), err)
		}
		if all, err := repos.Definitions.ListAll(ctx); err != nil || len(all) != 3 {
			t.Fatalf("ListAll = %d, %v; want 3", len(all), err)
		}
		if _, err := repos.Definitions.Get(ctx, "ws-b", "weekly"); !errors.Is(err, automation.ErrAutomationNotFound) {
			t.Fatalf("cross-workspace Get = %v, want ErrAutomationNotFound", err)
		}
	})

	t.Run("TheVersionIsTheCompareAndSwapToken", func(t *testing.T) {
		repos := factory(t)
		ctx := t.Context()
		if err := repos.Definitions.Create(ctx, definition("ws-a", "daily")); err != nil {
			t.Fatalf("Create: %v", err)
		}
		current, version, err := repos.Definitions.GetVersioned(ctx, "ws-a", "daily")
		if err != nil {
			t.Fatalf("GetVersioned: %v", err)
		}
		if version == "" || current.GetVersion() != version {
			t.Fatalf("version = %q, stored = %q; want the same non-empty token", version, current.GetVersion())
		}

		next := proto.Clone(current).(*agentsv1.Automation)
		next.Enabled = false
		written, err := repos.Definitions.UpdateIfVersion(ctx, next, version)
		if err != nil {
			t.Fatalf("UpdateIfVersion: %v", err)
		}
		if written == "" || written == version {
			t.Fatalf("written version = %q; want a fresh token, not %q", written, version)
		}
		// The token it replaced is stale now.
		stale := proto.Clone(next).(*agentsv1.Automation)
		stale.Enabled = true
		if _, err := repos.Definitions.UpdateIfVersion(ctx, stale, version); !errors.Is(err, automation.ErrAutomationVersionConflict) {
			t.Fatalf("stale UpdateIfVersion = %v, want ErrAutomationVersionConflict", err)
		}
		if _, err := repos.Definitions.UpdateIfVersion(ctx, stale, ""); !errors.Is(err, automation.ErrAutomationVersionConflict) {
			t.Fatalf("UpdateIfVersion without a version = %v, want ErrAutomationVersionConflict", err)
		}
		stored, err := repos.Definitions.Get(ctx, "ws-a", "daily")
		if err != nil || stored.GetEnabled() {
			t.Fatalf("stored = %+v, %v; want the disabled definition", stored, err)
		}
		// An unconditional Update still works, and moves the version on.
		stored.Enabled = true
		if err := repos.Definitions.Update(ctx, stored); err != nil {
			t.Fatalf("Update: %v", err)
		}
		_, after, err := repos.Definitions.GetVersioned(ctx, "ws-a", "daily")
		if err != nil || after == written {
			t.Fatalf("version after Update = %q, %v; want a fresh token", after, err)
		}
	})

	t.Run("DeleteReturnsWhatItRemoved", func(t *testing.T) {
		repos := factory(t)
		ctx := t.Context()
		if err := repos.Definitions.Create(ctx, definition("ws-a", "daily")); err != nil {
			t.Fatalf("Create: %v", err)
		}
		removed, err := repos.Definitions.Delete(ctx, "ws-a", "daily")
		if err != nil || removed.GetName() != "daily" {
			t.Fatalf("Delete = %+v, %v", removed, err)
		}
		if _, err := repos.Definitions.Delete(ctx, "ws-a", "daily"); !errors.Is(err, automation.ErrAutomationNotFound) {
			t.Fatalf("second Delete = %v, want ErrAutomationNotFound", err)
		}
	})

	t.Run("RunsPageNewestFirstWithACursor", func(t *testing.T) {
		repos := factory(t)
		ctx := t.Context()
		base := time.Date(2026, 6, 13, 10, 0, 0, 0, time.UTC)
		runs := []*agentsv1.AutomationRun{
			{Id: "old", WorkspaceId: "ws-a", AutomationName: "daily", Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING, StartedAt: timestamppb.New(base)},
			{Id: "new", WorkspaceId: "ws-a", AutomationName: "daily", Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING, StartedAt: timestamppb.New(base.Add(time.Hour))},
			{Id: "other-automation", WorkspaceId: "ws-a", AutomationName: "weekly", Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING, StartedAt: timestamppb.New(base.Add(2 * time.Hour))},
			{Id: "other-workspace", WorkspaceId: "ws-b", AutomationName: "daily", Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING, StartedAt: timestamppb.New(base.Add(3 * time.Hour))},
		}
		for _, run := range runs {
			if err := repos.Runs.Save(ctx, run); err != nil {
				t.Fatalf("Save(%s): %v", run.GetId(), err)
			}
		}
		page, next, err := repos.Runs.List(ctx, "ws-a", "daily", 1, "")
		if err != nil || len(page) != 1 || page[0].GetId() != "new" {
			t.Fatalf("page 1 = %v, %v; want [new]", runIDs(page), err)
		}
		if next == "" {
			t.Fatal("next token is empty, want another page")
		}
		page, next, err = repos.Runs.List(ctx, "ws-a", "daily", 1, next)
		if err != nil || len(page) != 1 || page[0].GetId() != "old" {
			t.Fatalf("page 2 = %v, %v; want [old]", runIDs(page), err)
		}
		if next != "" {
			t.Fatalf("next token = %q, want empty", next)
		}
		// A malformed token starts again from the first page.
		first, _, err := repos.Runs.List(ctx, "ws-a", "daily", 1, "not-a-token")
		if err != nil || len(first) != 1 || first[0].GetId() != "new" {
			t.Fatalf("List with a malformed token = %v, %v; want the first page", runIDs(first), err)
		}
		if _, err := repos.Runs.Get(ctx, "ws-b", "new"); !errors.Is(err, automation.ErrRunNotFound) {
			t.Fatalf("cross-workspace Get = %v, want ErrRunNotFound", err)
		}
	})

	t.Run("SaveUpdatesARunInPlace", func(t *testing.T) {
		repos := factory(t)
		ctx := t.Context()
		run := &agentsv1.AutomationRun{Id: "run-1", WorkspaceId: "ws-a", AutomationName: "daily",
			Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING, StartedAt: timestamppb.New(now)}
		if err := repos.Runs.Save(ctx, run); err != nil {
			t.Fatalf("Save: %v", err)
		}
		run.Status = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED
		run.FinishedAt = timestamppb.New(now.Add(time.Minute))
		if err := repos.Runs.Save(ctx, run); err != nil {
			t.Fatalf("Save update: %v", err)
		}
		stored, err := repos.Runs.Get(ctx, "ws-a", "run-1")
		if err != nil || stored.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED || stored.GetFinishedAt() == nil {
			t.Fatalf("stored = %+v, %v; want the succeeded run with its finish time", stored, err)
		}
		// An unfinished run has no finish time, which is what keeps retention
		// away from it.
		waiting := &agentsv1.AutomationRun{Id: "run-2", WorkspaceId: "ws-a", AutomationName: "approval",
			Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT, StartedAt: timestamppb.New(now)}
		if err := repos.Runs.Save(ctx, waiting); err != nil {
			t.Fatalf("Save waiting: %v", err)
		}
		back, err := repos.Runs.Get(ctx, "ws-a", "run-2")
		if err != nil || back.GetFinishedAt() != nil {
			t.Fatalf("waiting run = %+v, %v; want no finish time", back, err)
		}
	})

	t.Run("ListWaitingBySessionSpansWorkspaces", func(t *testing.T) {
		repos := factory(t)
		ctx := t.Context()
		for _, run := range []*agentsv1.AutomationRun{
			{Id: "waiting", WorkspaceId: "ws-a", AutomationName: "approval",
				Status:         agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT,
				SessionAppName: "automation:approval", SessionUserId: "automation:ws-a", SessionId: "automation:waiting",
				StartedAt: timestamppb.New(now)},
			{Id: "done", WorkspaceId: "ws-a", AutomationName: "approval",
				Status:         agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED,
				SessionAppName: "automation:approval", SessionUserId: "automation:ws-a", SessionId: "automation:waiting",
				StartedAt: timestamppb.New(now)},
			{Id: "other", WorkspaceId: "ws-a", AutomationName: "approval",
				Status:         agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT,
				SessionAppName: "automation:approval", SessionUserId: "automation:ws-a", SessionId: "automation:other",
				StartedAt: timestamppb.New(now)},
		} {
			if err := repos.Runs.Save(ctx, run); err != nil {
				t.Fatalf("Save(%s): %v", run.GetId(), err)
			}
		}
		got, err := repos.Runs.ListWaitingBySession(ctx, "automation:approval", "automation:ws-a", "automation:waiting")
		if err != nil || len(got) != 1 || got[0].GetId() != "waiting" {
			t.Fatalf("ListWaitingBySession = %v, %v; want [waiting]", runIDs(got), err)
		}
	})

	t.Run("TimeRangeAndStaleQueries", func(t *testing.T) {
		repos := factory(t)
		ctx := t.Context()
		base := time.Date(2026, 6, 13, 10, 0, 0, 0, time.UTC)
		for i, id := range []string{"early", "middle", "late"} {
			run := &agentsv1.AutomationRun{Id: id, WorkspaceId: "ws-a", AutomationName: "daily",
				Status: agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING, StartedAt: timestamppb.New(base.Add(time.Duration(i) * time.Hour))}
			if err := repos.Runs.Save(ctx, run); err != nil {
				t.Fatalf("Save(%s): %v", id, err)
			}
		}
		// An empty workspace spans every workspace (the operator dashboards).
		inRange, err := repos.Runs.ListByTimeRange(ctx, "", "daily", base.Add(-time.Hour), base.Add(90*time.Minute))
		if err != nil || len(inRange) != 2 || inRange[0].GetId() != "early" || inRange[1].GetId() != "middle" {
			t.Fatalf("ListByTimeRange = %v, %v; want [early middle] oldest first", runIDs(inRange), err)
		}
		stale, err := repos.Runs.ListStaleRunning(ctx, base.Add(90*time.Minute))
		if err != nil || len(stale) != 2 || stale[0].GetId() != "early" || stale[1].GetId() != "middle" {
			t.Fatalf("ListStaleRunning = %v, %v; want [early middle]", runIDs(stale), err)
		}
	})

	t.Run("StepRunsOrderWithinOneRun", func(t *testing.T) {
		repos := factory(t)
		ctx := t.Context()
		base := time.Date(2026, 6, 13, 10, 0, 0, 0, time.UTC)
		for _, stepRun := range []*agentsv1.AutomationStepRun{
			{Id: "second", WorkspaceId: "ws-a", RunId: "run-1", StepName: "notify", Order: 2, StartedAt: timestamppb.New(base.Add(time.Minute))},
			{Id: "first", WorkspaceId: "ws-a", RunId: "run-1", StepName: "summarize", Order: 1, StartedAt: timestamppb.New(base)},
			{Id: "other-run", WorkspaceId: "ws-a", RunId: "run-2", StepName: "ignore", Order: 1, StartedAt: timestamppb.New(base)},
			{Id: "other-workspace", WorkspaceId: "ws-b", RunId: "run-1", StepName: "ignore", Order: 1, StartedAt: timestamppb.New(base)},
		} {
			if err := repos.StepRuns.Save(ctx, stepRun); err != nil {
				t.Fatalf("Save(%s): %v", stepRun.GetId(), err)
			}
		}
		got, err := repos.StepRuns.ListByRun(ctx, "ws-a", "run-1")
		if err != nil || len(got) != 2 || got[0].GetId() != "first" || got[1].GetId() != "second" {
			t.Fatalf("ListByRun = %v, %v; want [first second]", stepIDs(got), err)
		}
		if _, err := repos.StepRuns.Get(ctx, "ws-b", "first"); !errors.Is(err, automation.ErrStepRunNotFound) {
			t.Fatalf("cross-workspace Get = %v, want ErrStepRunNotFound", err)
		}
	})
}

func names(list []*agentsv1.Automation) []string {
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = a.GetName()
	}
	return out
}

func runIDs(runs []*agentsv1.AutomationRun) []string {
	out := make([]string, len(runs))
	for i, run := range runs {
		out[i] = run.GetId()
	}
	return out
}

func stepIDs(stepRuns []*agentsv1.AutomationStepRun) []string {
	out := make([]string, len(stepRuns))
	for i, stepRun := range stepRuns {
		out[i] = stepRun.GetId()
	}
	return out
}
