// Package repotest is a conformance suite for planeprocessing.RuntimeRepository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/planeprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	received   = agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED
	queued     = agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_QUEUED
	processing = agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_PROCESSING
	succeeded  = agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_SUCCEEDED
	failed     = agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED
	uncertain  = agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED_UNCERTAIN
	noStatus   = agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_UNSPECIFIED
)

func record(activity string, status agentsv1.PlaneProcessingStatus) *agentsv1.PlaneProcessingRecord {
	return &agentsv1.PlaneProcessingRecord{
		WorkspaceId: "ws", AppId: "app", InstallationId: "inst", RunId: "run", ActivityId: activity, EventAction: "prompted", Status: status,
	}
}

// Run executes the conformance suite; factory returns a fresh, empty repository.
func Run(t *testing.T, factory func(t *testing.T) planeprocessing.RuntimeRepository) {
	project := func(t *testing.T, r planeprocessing.Repository, rec *agentsv1.PlaneProcessingRecord) {
		t.Helper()
		if err := r.Project(t.Context(), rec); err != nil {
			t.Fatalf("Project %v: %v", rec, err)
		}
	}
	find := func(t *testing.T, r planeprocessing.Repository, activity string) *agentsv1.PlaneProcessingRecord {
		t.Helper()
		got, err := r.FindByEvent(t.Context(), record(activity, noStatus))
		if err != nil {
			t.Fatalf("FindByEvent %s: %v", activity, err)
		}
		return got
	}

	t.Run("RecordsRoundTrip", func(t *testing.T) {
		r := factory(t)
		// Whole milliseconds, the coarsest precision a backend keeps.
		at := timestamppb.New(time.Now().Add(-time.Hour).Truncate(time.Millisecond))
		in := record("a", failed)
		in.PlaneWorkspaceId, in.BotUserId, in.EventType, in.DeliveryId, in.FailureReason, in.ReceivedAt = "pw", "bot", "agent_run", "d", "失败", at
		in.ActorUserId, in.AgentId, in.InvocationId, in.AcceptedOrder, in.BatchActivityIds = "u", "agent", "inv", 7, []string{"a", "b"}
		in.MemoryCaptureDisabledReason, in.QueueConfirmationStatus, in.ReplyDeliveryStatus, in.ExecutionFence = "mixed", "delivered", "pending", 1<<63+1
		created, err := r.Create(t.Context(), in)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		want := proto.Clone(in).(*agentsv1.PlaneProcessingRecord)
		want.Id, want.UpdatedAt = created.GetId(), created.GetUpdatedAt()
		if created.GetId() == "" || created.GetUpdatedAt() == nil || !proto.Equal(created, want) {
			t.Errorf("Create = %v, want %v", created, want)
		}
		for name, get := range map[string]func() (*agentsv1.PlaneProcessingRecord, error){
			"Get": func() (*agentsv1.PlaneProcessingRecord, error) { return r.Get(t.Context(), "ws", created.GetId()) },
			"FindByEvent": func() (*agentsv1.PlaneProcessingRecord, error) {
				return r.FindByEvent(t.Context(), record("a", noStatus))
			},
		} {
			got, err := get()
			if err == nil {
				want.UpdatedAt = got.GetUpdatedAt() // may be coarser
			}
			if err != nil || got.GetUpdatedAt() == nil || !proto.Equal(got, want) {
				t.Errorf("%s = %v, %v, want %v", name, got, err, want)
			}
		}
		if _, err := r.Create(t.Context(), record("a", received)); !errors.Is(err, planeprocessing.ErrDuplicate) {
			t.Errorf("a second record of the activity: %v, want ErrDuplicate", err)
		}
		if _, err := r.Get(t.Context(), "ws-2", created.GetId()); !errors.Is(err, planeprocessing.ErrNotFound) {
			t.Errorf("Get from another workspace: %v, want ErrNotFound", err)
		}
		for _, change := range []func(*agentsv1.PlaneProcessingRecord){
			func(e *agentsv1.PlaneProcessingRecord) { e.WorkspaceId = "ws-2" },
			func(e *agentsv1.PlaneProcessingRecord) { e.AppId = "app-2" },
			func(e *agentsv1.PlaneProcessingRecord) { e.InstallationId = "inst-2" },
			func(e *agentsv1.PlaneProcessingRecord) { e.RunId = "run-2" },
			func(e *agentsv1.PlaneProcessingRecord) { e.ActivityId = "b" },
			func(e *agentsv1.PlaneProcessingRecord) { e.EventAction = "created" },
		} {
			e := record("a", noStatus)
			change(e)
			if _, err := r.FindByEvent(t.Context(), e); !errors.Is(err, planeprocessing.ErrNotFound) {
				t.Errorf("FindByEvent %v: %v, want ErrNotFound", e, err)
			}
		}
	})

	t.Run("ListFiltersAndSorts", func(t *testing.T) {
		r := factory(t)
		start := time.Now().Truncate(time.Millisecond)
		for i, rec := range []*agentsv1.PlaneProcessingRecord{
			{WorkspaceId: "ws", AppId: "app", Id: "1", Status: queued},
			{WorkspaceId: "ws", AppId: "app-2", Id: "2", Status: failed},
			{WorkspaceId: "ws", AppId: "app", Id: "3", Status: failed},
			{WorkspaceId: "ws-2", AppId: "app", Id: "4", Status: failed},
		} {
			rec.ActivityId, rec.ReceivedAt = rec.GetId(), timestamppb.New(start.Add(time.Duration(i)*time.Minute))
			if _, err := r.Create(t.Context(), rec); err != nil {
				t.Fatalf("Create: %v", err)
			}
		}
		// The claim of a run is not a record.
		if _, err := r.Claim(t.Context(), "ws", "app", "inst", "run", "o", time.Now().Add(time.Minute)); err != nil {
			t.Fatalf("Claim: %v", err)
		}
		for name, tc := range map[string]struct {
			filter planeprocessing.Filter
			want   []string
		}{
			"everything": {planeprocessing.Filter{}, []string{"4", "3", "2", "1"}},
			"workspace":  {planeprocessing.Filter{WorkspaceID: "ws"}, []string{"3", "2", "1"}},
			"app":        {planeprocessing.Filter{WorkspaceID: "ws", AppID: "app"}, []string{"3", "1"}},
			"status":     {planeprocessing.Filter{WorkspaceID: "ws", Status: failed}, []string{"3", "2"}},
			"limit":      {planeprocessing.Filter{WorkspaceID: "ws", Limit: 2}, []string{"3", "2"}},
		} {
			rows, err := r.List(t.Context(), tc.filter)
			ids := []string{}
			for _, row := range rows {
				ids = append(ids, row.GetId())
			}
			if err != nil || !slices.Equal(ids, tc.want) {
				t.Errorf("%s: List = %q, %v, want %q", name, ids, err, tc.want)
			}
		}
	})

	t.Run("AProjectionCreatesOrMerges", func(t *testing.T) {
		r := factory(t)
		rec := record("a", uncertain)
		rec.FailureReason = "holder disappeared"
		project(t, r, rec)
		got := find(t, r, "a")
		if got.GetId() == "" || got.GetReceivedAt() == nil || got.GetStatus() != uncertain || got.GetFailureReason() != "holder disappeared" {
			t.Errorf("a projection without a record created %v", got)
		}
		project(t, r, record("b", received))
		running := record("b", processing)
		running.InvocationId, running.ExecutionFence, running.BatchActivityIds, running.MemoryCaptureDisabledReason = "inv", 2, []string{"b", "c"}, "mixed actors"
		project(t, r, running)
		created := find(t, r, "b")

		stale := record("b", failed)
		stale.InvocationId, stale.ExecutionFence = "former", 1
		project(t, r, stale)
		project(t, r, record("b", received))
		// Recovery knows the invocation, but neither its batch nor its fence.
		done := record("b", succeeded)
		done.InvocationId, done.BatchActivityIds = "inv", []string{"b"}
		project(t, r, done)
		for _, delivery := range []string{"delivered", "unconfirmed"} {
			update := record("b", noStatus)
			update.InvocationId, update.ReplyDeliveryStatus = "inv", delivery
			project(t, r, update)
		}
		got = find(t, r, "b")
		if got.GetId() != created.GetId() || !proto.Equal(got.GetReceivedAt(), created.GetReceivedAt()) || got.GetStatus() != succeeded ||
			got.GetInvocationId() != "inv" || got.GetExecutionFence() != 2 || !slices.Equal(got.GetBatchActivityIds(), []string{"b", "c"}) ||
			got.GetMemoryCaptureDisabledReason() != "mixed actors" || got.GetReplyDeliveryStatus() != "delivered" {
			t.Errorf("the record became %v", got)
		}
		if rows, err := r.List(t.Context(), planeprocessing.Filter{Status: succeeded}); err != nil || len(rows) != 1 {
			t.Errorf("List by the merged status = %v, %v", rows, err)
		}
	})

	t.Run("ProjectionsAtOnceLoseNothing", func(t *testing.T) {
		r := factory(t)
		const rounds, writers = 12, 12
		for round := range rounds {
			activity := fmt.Sprint(round)
			var wg sync.WaitGroup
			for i := range writers {
				wg.Go(func() {
					rec := record(activity, processing)
					rec.InvocationId, rec.ExecutionFence, rec.AgentId = "inv", uint64(i+1), fmt.Sprint(i+1)
					if i%3 == 0 {
						rec = record(activity, received)
					}
					if err := r.Project(t.Context(), rec); err != nil {
						t.Errorf("Project: %v", err)
					}
				})
			}
			wg.Wait()
			if got := find(t, r, activity); got.GetExecutionFence() != writers || got.GetAgentId() != fmt.Sprint(writers) || got.GetStatus() != processing {
				t.Fatalf("the record is %v, want the state of fence %d", got, writers)
			}
		}
		if rows, err := r.List(t.Context(), planeprocessing.Filter{}); err != nil || len(rows) != rounds {
			t.Errorf("List = %d records, %v, want %d", len(rows), err, rounds)
		}
	})

	t.Run("ARunHasOneHolder", func(t *testing.T) {
		r := factory(t)
		key := planeprocessing.RunKey("ws", "app", "inst", "run")
		expiry := time.Now().Add(time.Minute)
		var mu sync.Mutex
		var claims []planeprocessing.Claim
		var wg sync.WaitGroup
		for i := range 10 {
			wg.Go(func() {
				owner := fmt.Sprint(i)
				c, err := r.Claim(t.Context(), "ws", "app", "inst", "run", owner, expiry)
				if errors.Is(err, planeprocessing.ErrClaimConflict) {
					return
				}
				if err != nil || c.Owner != owner || c.Fence != 1 || c.Revision != 1 || c.ExpiresAt.Sub(expiry).Abs() > time.Millisecond {
					t.Errorf("Claim by %s = %+v, %v", owner, c, err)
				}
				mu.Lock()
				defer mu.Unlock()
				claims = append(claims, c)
			})
		}
		wg.Wait()
		if len(claims) != 1 {
			t.Fatalf("%d claims succeeded", len(claims))
		}
		first := claims[0]
		if _, err := r.Claim(t.Context(), "ws-2", "app", "inst", "run", "other", expiry); err != nil {
			t.Errorf("claiming the run of another workspace: %v", err)
		}
		renewed, err := r.Renew(t.Context(), key, first, expiry.Add(time.Minute))
		if err != nil || !renewed.ExpiresAt.Equal(expiry.Add(time.Minute)) || renewed.Fence != first.Fence || renewed.Owner != first.Owner {
			t.Errorf("Renew = %+v, %v", renewed, err)
		}
		for name, change := range map[string]func(*planeprocessing.Claim){
			"owner": func(c *planeprocessing.Claim) { c.Owner = "x" },
			"fence": func(c *planeprocessing.Claim) { c.Fence++ },
		} {
			c := first
			change(&c)
			if _, err := r.Renew(t.Context(), key, c, expiry); !errors.Is(err, planeprocessing.ErrClaimExpired) {
				t.Errorf("Renew with another %s: %v, want ErrClaimExpired", name, err)
			}
			if err := r.Complete(t.Context(), key, c); !errors.Is(err, planeprocessing.ErrClaimExpired) {
				t.Errorf("Complete with another %s: %v, want ErrClaimExpired", name, err)
			}
		}
		if err := r.Complete(t.Context(), key, first); err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if err := r.Complete(t.Context(), key, first); !errors.Is(err, planeprocessing.ErrClaimExpired) {
			t.Errorf("Complete again: %v, want ErrClaimExpired", err)
		}
		next, err := r.Claim(t.Context(), "ws", "app", "inst", "run", first.Owner, expiry)
		if err != nil || next.Fence <= first.Fence || next.Revision <= first.Revision {
			t.Errorf("the next Claim = %+v, %v, want a higher fence than %d", next, err, first.Fence)
		}
	})

	t.Run("ALapsedClaimIsLost", func(t *testing.T) {
		r := factory(t)
		key := planeprocessing.RunKey("ws", "app", "inst", "run")
		first, err := r.Claim(t.Context(), "ws", "app", "inst", "run", "first", time.Now().Add(-time.Second))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		if _, err := r.Renew(t.Context(), key, first, time.Now().Add(time.Minute)); !errors.Is(err, planeprocessing.ErrClaimExpired) {
			t.Errorf("Renew: %v, want ErrClaimExpired", err)
		}
		if err := r.Complete(t.Context(), key, first); !errors.Is(err, planeprocessing.ErrClaimExpired) {
			t.Errorf("Complete: %v, want ErrClaimExpired", err)
		}
		second, err := r.Claim(t.Context(), "ws", "app", "inst", "run", "second", time.Now().Add(time.Minute))
		if err != nil || second.Fence <= first.Fence {
			t.Errorf("Claim = %+v, %v, want a higher fence than %d", second, err, first.Fence)
		}
		if err := r.Complete(t.Context(), key, planeprocessing.Claim{Owner: "x", Fence: 1}); !errors.Is(err, planeprocessing.ErrClaimExpired) {
			t.Errorf("Complete by a stranger: %v, want ErrClaimExpired", err)
		}
	})
}
