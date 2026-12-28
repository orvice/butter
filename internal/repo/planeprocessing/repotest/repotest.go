// Package repotest is a conformance suite every planeprocessing store must
// pass: the record repository, the projection merge, and the execution claim.
package repotest

import (
	"errors"
	"testing"
	"time"

	planeprocessing "go.orx.me/apps/butter/internal/repo/planeprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Factory builds a fresh, empty store per test.
type Factory func(t *testing.T) planeprocessing.RuntimeRepository

func record(activityID, action string, status agentsv1.PlaneProcessingStatus) *agentsv1.PlaneProcessingRecord {
	return &agentsv1.PlaneProcessingRecord{
		WorkspaceId: "ws-a", AppId: "app-1", InstallationId: "inst-1", RunId: "run-1",
		ActivityId: activityID, EventAction: action, EventType: "activity",
		Status: status,
	}
}

// Run exercises the conformance suite.
func Run(t *testing.T, factory Factory) {
	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("OneRecordPerActivityAndAction", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		created, err := repo.Create(ctx, record("a-1", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED))
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if created.GetId() == "" || created.GetReceivedAt() == nil {
			t.Fatalf("created = %+v; want an ID and a received time", created)
		}
		if _, err := repo.Create(ctx, record("a-1", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED)); !errors.Is(err, planeprocessing.ErrDuplicate) {
			t.Fatalf("duplicate Create = %v, want ErrDuplicate", err)
		}
		// Another action of the same Activity is a different record.
		if _, err := repo.Create(ctx, record("a-1", "updated", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED)); err != nil {
			t.Fatalf("Create for another action: %v", err)
		}
		got, err := repo.Get(ctx, "ws-a", created.GetId())
		if err != nil || got.GetActivityId() != "a-1" || got.GetEventAction() != "created" {
			t.Fatalf("Get = %+v, %v", got, err)
		}
		if _, err := repo.Get(ctx, "ws-b", created.GetId()); !errors.Is(err, planeprocessing.ErrNotFound) {
			t.Fatalf("cross-workspace Get = %v, want ErrNotFound", err)
		}
	})

	t.Run("ProjectionMergesIntoTheStoredRecord", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		if _, err := repo.Create(ctx, record("a-1", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED)); err != nil {
			t.Fatalf("Create: %v", err)
		}
		next := record("a-1", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_PROCESSING)
		next.InvocationId = "inv-1"
		next.ExecutionFence = 4
		if err := repo.Project(ctx, next); err != nil {
			t.Fatalf("Project: %v", err)
		}
		stored, err := repo.FindByEvent(ctx, record("a-1", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_UNSPECIFIED))
		if err != nil {
			t.Fatalf("FindByEvent: %v", err)
		}
		if stored.GetStatus() != agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_PROCESSING ||
			stored.GetInvocationId() != "inv-1" || stored.GetExecutionFence() != 4 {
			t.Fatalf("stored = %+v; want the merged observation", stored)
		}
		// A late observer from an expired holder is refused by the merge.
		stale := record("a-1", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED)
		stale.InvocationId = "inv-0"
		stale.ExecutionFence = 2
		if err := repo.Project(ctx, stale); err != nil {
			t.Fatalf("Project of a stale fence: %v", err)
		}
		stored, _ = repo.FindByEvent(ctx, record("a-1", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_UNSPECIFIED))
		if stored.GetStatus() != agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_PROCESSING || stored.GetInvocationId() != "inv-1" {
			t.Fatalf("stored = %+v; a stale fence must not overwrite the newer projection", stored)
		}
	})

	t.Run("UpdateStatusProjectsOntoTheEventRecord", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		if _, err := repo.Create(ctx, record("a-1", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED)); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if err := repo.UpdateStatus(ctx, "ws-a", "app-1", "inst-1", "run-1", "a-1", "created",
			agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_SUCCEEDED, ""); err != nil {
			t.Fatalf("UpdateStatus: %v", err)
		}
		stored, err := repo.FindByEvent(ctx, record("a-1", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_UNSPECIFIED))
		if err != nil || stored.GetStatus() != agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_SUCCEEDED {
			t.Fatalf("stored = %+v, %v; want SUCCEEDED", stored, err)
		}
		if err := repo.UpdateStatus(ctx, "ws-a", "app-1", "inst-1", "run-1", "missing", "created",
			agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_SUCCEEDED, ""); !errors.Is(err, planeprocessing.ErrNotFound) {
			t.Fatalf("UpdateStatus of a missing record = %v, want ErrNotFound", err)
		}
	})

	t.Run("ListIsFilteredAndNewestFirst", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		for i, id := range []string{"a-1", "a-2", "a-3"} {
			record := record(id, "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED)
			record.ReceivedAt = timestamppb.New(now.Add(time.Duration(i) * time.Second))
			if _, err := repo.Create(ctx, record); err != nil {
				t.Fatalf("Create(%s): %v", id, err)
			}
		}
		other := record("a-4", "created", agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED)
		other.AppId = "app-2"
		other.ReceivedAt = timestamppb.New(now.Add(3 * time.Second))
		if _, err := repo.Create(ctx, other); err != nil {
			t.Fatalf("Create(other app): %v", err)
		}
		all, err := repo.List(ctx, planeprocessing.Filter{WorkspaceID: "ws-a"})
		if err != nil || len(all) != 4 || all[0].GetActivityId() != "a-4" {
			t.Fatalf("List = %d records, %v; want 4 newest first", len(all), err)
		}
		byApp, _ := repo.List(ctx, planeprocessing.Filter{WorkspaceID: "ws-a", AppID: "app-1"})
		if len(byApp) != 3 {
			t.Fatalf("List by App = %d, want 3", len(byApp))
		}
		limited, _ := repo.List(ctx, planeprocessing.Filter{WorkspaceID: "ws-a", Limit: 2})
		if len(limited) != 2 {
			t.Fatalf("List with limit = %d, want 2", len(limited))
		}
		byStatus, _ := repo.List(ctx, planeprocessing.Filter{WorkspaceID: "ws-a", Status: agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED})
		if len(byStatus) != 0 {
			t.Fatalf("List by status = %d, want 0", len(byStatus))
		}
	})

	t.Run("ClaimIsExclusiveUntilTheLeaseLapses", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		first, err := repo.Claim(ctx, "ws-a", "app-1", "inst-1", "run-1", "owner-a", now.Add(time.Minute))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		if first.Owner != "owner-a" || first.Fence == 0 {
			t.Fatalf("claim = %+v; want the owner and a fence", first)
		}
		if _, err := repo.Claim(ctx, "ws-a", "app-1", "inst-1", "run-1", "owner-b", now.Add(time.Minute)); !errors.Is(err, planeprocessing.ErrClaimConflict) {
			t.Fatalf("Claim during a live lease = %v, want ErrClaimConflict", err)
		}
		// A different run is a different lease.
		if _, err := repo.Claim(ctx, "ws-a", "app-1", "inst-1", "run-2", "owner-b", now.Add(time.Minute)); err != nil {
			t.Fatalf("Claim of another run: %v", err)
		}
		// A run whose lease lapsed before it was taken is claimable again, and
		// both counters move past the holder that lost it.
		lapsed, err := repo.Claim(ctx, "ws-a", "app-1", "inst-1", "run-3", "owner-a", now.Add(-time.Minute))
		if err != nil {
			t.Fatalf("Claim of an unheld run: %v", err)
		}
		second, err := repo.ReclaimExpired(ctx, "ws-a", "app-1", "inst-1", "run-3", "owner-b", now.Add(time.Minute))
		if err != nil {
			t.Fatalf("ReclaimExpired: %v", err)
		}
		if second.Fence <= lapsed.Fence || second.Revision <= lapsed.Revision {
			t.Fatalf("reclaim = %+v; want both counters past the first claim %+v", second, lapsed)
		}
		// The replaced holder can no longer renew what it lost.
		if _, err := repo.Renew(ctx, "ws-a:app-1:inst-1:run-3", lapsed, now.Add(2*time.Minute)); !errors.Is(err, planeprocessing.ErrClaimExpired) {
			t.Fatalf("Renew of a replaced claim = %v, want ErrClaimExpired", err)
		}
	})

	t.Run("RenewAndCompleteAreFencedOnTheClaim", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		claim, err := repo.Claim(ctx, "ws-a", "app-1", "inst-1", "run-1", "owner-a", now.Add(time.Minute))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		key := "ws-a:app-1:inst-1:run-1"
		if _, err := repo.Renew(ctx, key, claim, now.Add(2*time.Minute)); err != nil {
			t.Fatalf("Renew: %v", err)
		}
		// A stale fence from a replaced holder is refused.
		stale := planeprocessing.Claim{Owner: "owner-a", Revision: claim.Revision, Fence: claim.Fence + 1, ExpiresAt: claim.ExpiresAt}
		if _, err := repo.Renew(ctx, key, stale, now.Add(3*time.Minute)); !errors.Is(err, planeprocessing.ErrClaimExpired) {
			t.Fatalf("Renew with a stale fence = %v, want ErrClaimExpired", err)
		}
		if err := repo.Complete(ctx, key, stale); !errors.Is(err, planeprocessing.ErrClaimExpired) {
			t.Fatalf("Complete with a stale fence = %v, want ErrClaimExpired", err)
		}
		if err := repo.Complete(ctx, key, claim); err != nil {
			t.Fatalf("Complete: %v", err)
		}
		// A completed lease is free, so the run is claimable at once.
		if _, err := repo.Claim(ctx, "ws-a", "app-1", "inst-1", "run-1", "owner-b", now.Add(time.Minute)); err != nil {
			t.Fatalf("Claim after Complete: %v", err)
		}
	})

	t.Run("RecoverExpiredFreesLapsedLeases", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		claim, err := repo.Claim(ctx, "ws-a", "app-1", "inst-1", "run-1", "owner-a", now.Add(-time.Second))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		if err := repo.RecoverExpired(ctx, now); err != nil {
			t.Fatalf("RecoverExpired: %v", err)
		}
		// The dead holder's fence no longer renews or completes.
		key := "ws-a:app-1:inst-1:run-1"
		if _, err := repo.Renew(ctx, key, claim, now.Add(time.Minute)); !errors.Is(err, planeprocessing.ErrClaimExpired) {
			t.Fatalf("Renew after recovery = %v, want ErrClaimExpired", err)
		}
		if _, err := repo.Claim(ctx, "ws-a", "app-1", "inst-1", "run-1", "owner-b", now.Add(time.Minute)); err != nil {
			t.Fatalf("Claim after recovery: %v", err)
		}
	})
}
