package application

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"go.orx.me/apps/butter/internal/repo/auth"
	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	runtimeautomation "go.orx.me/apps/butter/internal/runtime/automation"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestDashboard_RequiresAdmin(t *testing.T) {
	svc := NewDashboardServiceServer(nil, nil)

	t.Run("non-admin user is rejected", func(t *testing.T) {
		ctx := auth.WithAuthenticated(context.Background(), &agentsv1.User{Id: "u-1", Role: "member"}, &auth.Session{})

		if _, err := svc.GetOverview(ctx, connect.NewRequest(&agentsv1.GetOverviewRequest{})); !isPermissionDenied(err) {
			t.Errorf("GetOverview: expected PermissionDenied, got %v", err)
		}
		if _, err := svc.GetActivityFeed(ctx, connect.NewRequest(&agentsv1.GetActivityFeedRequest{})); !isPermissionDenied(err) {
			t.Errorf("GetActivityFeed: expected PermissionDenied, got %v", err)
		}
		if _, err := svc.GetAutomationRunTimeseries(ctx, connect.NewRequest(&agentsv1.GetAutomationRunTimeseriesRequest{})); !isPermissionDenied(err) {
			t.Errorf("GetAutomationRunTimeseries: expected PermissionDenied, got %v", err)
		}
		if _, err := svc.GetActivityMetrics(ctx, connect.NewRequest(&agentsv1.GetActivityMetricsRequest{})); !isPermissionDenied(err) {
			t.Errorf("GetActivityMetrics: expected PermissionDenied, got %v", err)
		}
	})

	t.Run("admin user is allowed", func(t *testing.T) {
		ctx := auth.WithAuthenticated(context.Background(), &agentsv1.User{Id: "u-1", Role: "admin"}, &auth.Session{})

		// GetActivityFeed short-circuits when invRepo is nil, so admin is enough to
		// confirm the guard does not reject them.
		if _, err := svc.GetActivityFeed(ctx, connect.NewRequest(&agentsv1.GetActivityFeedRequest{})); err != nil {
			t.Errorf("GetActivityFeed admin: unexpected error %v", err)
		}
	})

	t.Run("WithAdmin context is allowed", func(t *testing.T) {
		ctx := auth.WithAdmin(context.Background())

		if _, err := svc.GetActivityFeed(ctx, connect.NewRequest(&agentsv1.GetActivityFeedRequest{})); err != nil {
			t.Errorf("GetActivityFeed admin-tagged: unexpected error %v", err)
		}
	})
}

func TestDashboard_ActivityMetrics(t *testing.T) {
	inv := invocationmemory.New()
	ctx := auth.WithAdmin(context.Background())
	now := time.Now().UTC()

	save := func(id string, started time.Time, status agentsv1.InvocationStatus) {
		if err := inv.Save(ctx, &agentsv1.Invocation{
			Id:        id,
			AgentName: "agent-a",
			StartedAt: timestamppb.New(started),
			Status:    status,
		}); err != nil {
			t.Fatalf("save invocation %s: %v", id, err)
		}
	}
	// Within a 7d window: one succeeded, one failed.
	save("in-1", now.Add(-2*time.Hour), agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED)
	save("in-2", now.Add(-48*time.Hour), agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED)
	// Outside the 7d window: must not be counted.
	save("out-1", now.Add(-10*24*time.Hour), agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED)

	svc := NewDashboardServiceServer(nil, nil)
	svc.SetInvocationRepo(inv)

	resp, err := svc.GetActivityMetrics(ctx, connect.NewRequest(&agentsv1.GetActivityMetricsRequest{
		Range: agentsv1.GetActivityMetricsRequest_RANGE_7D,
	}))
	if err != nil {
		t.Fatalf("GetActivityMetrics: %v", err)
	}
	msg := resp.Msg
	if msg.GetAgentRuns() != 2 {
		t.Errorf("agent_runs = %d, want 2", msg.GetAgentRuns())
	}
	if msg.GetAgentRunsFailed() != 1 {
		t.Errorf("agent_runs_failed = %d, want 1", msg.GetAgentRunsFailed())
	}
	if msg.GetAutomationRuns() != 0 {
		t.Errorf("automation_runs = %d, want 0 (no run repo wired)", msg.GetAutomationRuns())
	}
	if msg.GetWindowStart() == nil || msg.GetWindowEnd() == nil {
		t.Errorf("window bounds should be populated: start=%v end=%v", msg.GetWindowStart(), msg.GetWindowEnd())
	}
}

func TestDashboard_ActivityFeedKinds(t *testing.T) {
	ctx := auth.WithAdmin(context.Background())
	now := time.Now().UTC()
	tests := []struct {
		status      agentsv1.InvocationStatus
		errText     string
		wantKind    string
		wantMessage string
	}{
		{agentsv1.InvocationStatus_INVOCATION_STATUS_QUEUED, "", "invocation", "hello"},
		{agentsv1.InvocationStatus_INVOCATION_STATUS_RUNNING, "", "invocation", "hello"},
		{agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED, "", "execution_completed", "hello"},
		{agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED, "boom", "error", "boom"},
		{agentsv1.InvocationStatus_INVOCATION_STATUS_CANCELLED, "", "execution_cancelled", "hello"},
	}
	for _, tt := range tests {
		t.Run(tt.status.String(), func(t *testing.T) {
			inv := invocationmemory.New()
			if err := inv.Save(ctx, &agentsv1.Invocation{
				Id: "inv-1", AgentName: "agent-a", Input: "hello", Error: tt.errText,
				StartedAt: timestamppb.New(now), Status: tt.status,
			}); err != nil {
				t.Fatal(err)
			}
			svc := NewDashboardServiceServer(nil, nil)
			svc.SetInvocationRepo(inv)

			resp, err := svc.GetActivityFeed(ctx, connect.NewRequest(&agentsv1.GetActivityFeedRequest{}))
			if err != nil {
				t.Fatal(err)
			}
			events := resp.Msg.GetEvents()
			if len(events) != 1 {
				t.Fatalf("events = %d, want 1", len(events))
			}
			if events[0].GetKind() != tt.wantKind || events[0].GetMessage() != tt.wantMessage {
				t.Errorf("kind = %q, message = %q, want %q and %q",
					events[0].GetKind(), events[0].GetMessage(), tt.wantKind, tt.wantMessage)
			}
		})
	}
}

func isPermissionDenied(err error) bool {
	twerr, ok := err.(*connect.Error)
	return ok && twerr.Code() == connect.CodePermissionDenied
}

func TestDashboard_AutomationRuns(t *testing.T) {
	ctx := auth.WithAdmin(context.Background())
	defRepo := runtimeautomation.NewMemoryDefinitionRepo()
	runRepo := runtimeautomation.NewMemoryRunRepo()
	for _, name := range []string{"a", "b"} {
		if err := defRepo.Create(ctx, validAutomation(name)); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	save := func(id, name string, started time.Time, status agentsv1.AutomationRunStatus) {
		t.Helper()
		if err := runRepo.Save(ctx, &agentsv1.AutomationRun{
			Id: id, WorkspaceId: wsTest, AutomationName: name, Status: status, StartedAt: timestamppb.New(started),
		}); err != nil {
			t.Fatal(err)
		}
	}
	save("r1", "a", now.Add(-time.Minute), agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED)
	save("r2", "a", now.Add(-2*time.Minute), agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED)
	save("r3", "b", now.Add(-3*time.Minute), agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED)
	save("old", "a", now.Add(-10*24*time.Hour), agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED)

	svc := NewDashboardServiceServer(nil, nil)
	svc.SetAutomationRunRepo(runRepo)
	svc.SetAutomationRepo(defRepo)

	metrics, err := svc.GetActivityMetrics(ctx, connect.NewRequest(&agentsv1.GetActivityMetricsRequest{Range: agentsv1.GetActivityMetricsRequest_RANGE_7D}))
	if err != nil {
		t.Fatal(err)
	}
	if metrics.Msg.GetAutomationRuns() != 3 || metrics.Msg.GetAutomationRunsFailed() != 1 {
		t.Fatalf("metrics runs=%d failed=%d, want 3 and 1", metrics.Msg.GetAutomationRuns(), metrics.Msg.GetAutomationRunsFailed())
	}

	sum := func(name string) (success, failed int32) {
		t.Helper()
		resp, err := svc.GetAutomationRunTimeseries(ctx, connect.NewRequest(&agentsv1.GetAutomationRunTimeseriesRequest{
			Range: agentsv1.GetAutomationRunTimeseriesRequest_RANGE_1D, AutomationName: name,
		}))
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range resp.Msg.GetBuckets() {
			success += b.GetSuccess()
			failed += b.GetError()
		}
		return
	}
	// Skipped runs are not outcomes; the 10-day-old run is outside the window.
	if s, f := sum(""); s != 1 || f != 1 {
		t.Fatalf("timeseries success=%d failed=%d, want 1 and 1", s, f)
	}
	if s, f := sum("b"); s != 0 || f != 0 {
		t.Fatalf("timeseries for b success=%d failed=%d, want 0 and 0", s, f)
	}
}
