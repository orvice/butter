// Package repotest is a conformance suite for plane.DeliveryStore
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/runtime/plane"
)

// Run executes the conformance suite; factory returns a fresh, empty store.
func Run(t *testing.T, factory func(t *testing.T) plane.DeliveryStore) {
	// Whole milliseconds, the coarsest precision a backend keeps.
	now := time.Now().UTC().Truncate(time.Millisecond)
	create := func(t *testing.T, s plane.DeliveryStore, r *plane.DeliveryAttempt) {
		t.Helper()
		if err := s.Create(t.Context(), r); err != nil {
			t.Fatalf("Create %s: %v", r.Key, err)
		}
	}
	claim := func(t *testing.T, s plane.DeliveryStore, token string, at time.Time) *plane.DeliveryAttempt {
		t.Helper()
		r, err := s.Claim(t.Context(), "k", token, at, time.Minute)
		if err != nil {
			t.Fatalf("Claim by %s: %v", token, err)
		}
		return r
	}
	// utc puts times into one zone, so that records can be compared.
	utc := func(r *plane.DeliveryAttempt) *plane.DeliveryAttempt {
		if r == nil {
			return nil
		}
		r.UpdatedAt = r.UpdatedAt.UTC()
		for _, at := range []*time.Time{r.ClaimedAt, r.LeaseUntil} {
			if at != nil {
				*at = at.UTC()
			}
		}
		return r
	}
	stored := func(t *testing.T, s plane.DeliveryStore, want *plane.DeliveryAttempt) {
		t.Helper()
		if got, err := s.Get(t.Context(), want.Key); err != nil || !reflect.DeepEqual(utc(got), want) {
			t.Errorf("Get = %+v, %v, want %+v", got, err, want)
		}
	}
	retryable := func(key string) *plane.DeliveryAttempt {
		return &plane.DeliveryAttempt{Key: key, Status: plane.DeliveryRetryable}
	}

	t.Run("EveryFieldRoundTrips", func(t *testing.T) {
		s := factory(t)
		claimed, until := now, now.Add(time.Minute)
		member := func(id string) *plane.Event {
			return &plane.Event{WorkspaceID: "ws", AgentRunID: "run", ActivityID: id, Prompt: "提示", AcceptedOrder: 7, InvocationID: "inv", ExecutionFence: 3, Raw: []byte{0, 1, 0xff}}
		}
		e := member("a-1")
		e.StopTarget, e.AppID, e.InstallationID, e.PlaneInstallationID, e.PlaneWorkspaceID, e.BotUserID = "stop", "app", "inst", "ext", "pw", "bot"
		e.Type, e.Action, e.DeliveryID, e.EventHeader, e.ReceivedAt, e.Signal = "agent_run", "prompted", "d", "h", 42, "s"
		e.ActorUserID, e.Stop, e.AgentID, e.ActivityType = "actor", true, "agent", plane.ActivityThought
		// Recovering the delivery updates the record of every member.
		e.Members = []*plane.Event{member("a-1"), member("a-2")}
		want := &plane.DeliveryAttempt{
			Key: "k", Event: e, Reply: "回复 \x00 <b>", Status: plane.DeliveryPending, Attempts: 2, LastError: "e", UpdatedAt: now,
			ClaimedAt: &claimed, ClaimToken: "t", LeaseUntil: &until, OwnerConfirmed: true, WorkspaceID: "ws", AppID: "app", InstallationID: "inst",
		}
		create(t, s, want)
		stored(t, s, want)
		create(t, s, &plane.DeliveryAttempt{Key: "bare", Status: plane.DeliveryRetryable})
		stored(t, s, &plane.DeliveryAttempt{Key: "bare", Status: plane.DeliveryRetryable})
		if err := s.Create(t.Context(), retryable("k")); !errors.Is(err, plane.ErrDeliveryAlreadyExists) {
			t.Errorf("creating it again: %v, want ErrDeliveryAlreadyExists", err)
		}
		stored(t, s, want)
		if _, err := s.Get(t.Context(), "none"); !errors.Is(err, plane.ErrDeliveryNotFound) {
			t.Errorf("Get: %v, want ErrDeliveryNotFound", err)
		}
	})

	t.Run("AClaimIsExclusive", func(t *testing.T) {
		s := factory(t)
		if _, err := s.Claim(t.Context(), "k", "t", now, time.Minute); !errors.Is(err, plane.ErrDeliveryNotFound) {
			t.Errorf("Claim without a delivery: %v, want ErrDeliveryNotFound", err)
		}
		until := now.Add(time.Minute)
		for round := range 8 {
			key := "k"
			if round > 0 {
				key = fmt.Sprint("k", round)
			}
			create(t, s, &plane.DeliveryAttempt{Key: key, Status: plane.DeliveryRetryable, Reply: "r"})
			results := make([]*plane.DeliveryAttempt, 8)
			var wg sync.WaitGroup
			for i := range results {
				wg.Go(func() {
					r, err := s.Claim(t.Context(), key, fmt.Sprint(i), now, time.Minute)
					if err != nil && !errors.Is(err, plane.ErrDeliveryInProgress) {
						t.Errorf("Claim: %v, want ErrDeliveryInProgress", err)
					}
					results[i] = r
				})
			}
			wg.Wait()
			winners := 0
			for i, r := range results {
				if r == nil {
					continue
				}
				winners++
				want := &plane.DeliveryAttempt{Key: key, Status: plane.DeliveryPending, Reply: "r", Attempts: 1, UpdatedAt: now, ClaimedAt: &now, ClaimToken: fmt.Sprint(i), LeaseUntil: &until}
				if !reflect.DeepEqual(utc(r), want) {
					t.Errorf("Claim = %+v, want %+v", r, want)
				}
				stored(t, s, want)
			}
			if winners != 1 {
				t.Fatalf("round %d: %d claims succeeded", round, winners)
			}
		}
		// Plane may have received it, so the lapse of the lease frees nothing.
		if _, err := s.Claim(t.Context(), "k", "late", now.Add(time.Hour), time.Minute); !errors.Is(err, plane.ErrDeliveryInProgress) {
			t.Errorf("claiming a pending delivery whose lease lapsed: %v, want ErrDeliveryInProgress", err)
		}
	})

	t.Run("AFormerHolderChangesNothing", func(t *testing.T) {
		s := factory(t)
		create(t, s, retryable("k"))
		first := claim(t, s, "first", now)
		again := *first
		again.Status, again.ClaimToken, again.LeaseUntil = plane.DeliveryRetryable, "", nil
		if err := s.PutOwned(t.Context(), &again, "first"); err != nil {
			t.Fatalf("PutOwned: %v", err)
		}
		second := claim(t, s, "second", now.Add(time.Second))
		if second.Attempts != 2 {
			t.Errorf("Attempts = %d, want 2", second.Attempts)
		}
		late := *first
		late.Status = plane.DeliveryDelivered
		if err := s.PutOwned(t.Context(), &late, "first"); !errors.Is(err, plane.ErrDeliveryLeaseLost) {
			t.Errorf("PutOwned by a former holder: %v, want ErrDeliveryLeaseLost", err)
		}
		if err := s.CompareAndSwap(t.Context(), first, &late); !errors.Is(err, plane.ErrDeliveryInProgress) {
			t.Errorf("CompareAndSwap from an old state: %v, want ErrDeliveryInProgress", err)
		}
		stored(t, s, utc(second))
		missing := retryable("none")
		if err := s.PutOwned(t.Context(), missing, ""); !errors.Is(err, plane.ErrDeliveryLeaseLost) {
			t.Errorf("PutOwned without a delivery: %v, want ErrDeliveryLeaseLost", err)
		}
		if err := s.CompareAndSwap(t.Context(), missing, missing); !errors.Is(err, plane.ErrDeliveryInProgress) {
			t.Errorf("CompareAndSwap without a delivery: %v, want ErrDeliveryInProgress", err)
		}
	})

	t.Run("CompareAndSwapComparesTheState", func(t *testing.T) {
		s := factory(t)
		create(t, s, retryable("k"))
		current := claim(t, s, "t", now)
		after := &plane.DeliveryAttempt{Key: "k", Status: plane.DeliveryUnknown, Attempts: 1, LastError: "lapsed"}
		for name, change := range map[string]func(*plane.DeliveryAttempt){
			"status":   func(r *plane.DeliveryAttempt) { r.Status = plane.DeliveryRetryable },
			"attempts": func(r *plane.DeliveryAttempt) { r.Attempts = 0 },
			"token":    func(r *plane.DeliveryAttempt) { r.ClaimToken = "" },
		} {
			before := *current
			change(&before)
			if err := s.CompareAndSwap(t.Context(), &before, after); !errors.Is(err, plane.ErrDeliveryInProgress) {
				t.Errorf("CompareAndSwap with another %s: %v, want ErrDeliveryInProgress", name, err)
			}
		}
		if err := s.CompareAndSwap(t.Context(), current, after); err != nil {
			t.Fatalf("CompareAndSwap: %v", err)
		}
		stored(t, s, after)
		again := *after
		again.Status = plane.DeliveryRetryable
		if err := s.CompareAndSwap(t.Context(), after, &again); err != nil { // both without a token
			t.Fatalf("CompareAndSwap: %v", err)
		}
		claim(t, s, "t2", now)
	})

	t.Run("OnlyUnfinishedDeliveriesAreRecoverable", func(t *testing.T) {
		s := factory(t)
		for _, status := range []plane.DeliveryStatus{plane.DeliveryPending, plane.DeliveryDelivered, plane.DeliveryRetryable, plane.DeliveryPermanentFailure, plane.DeliveryUnknown} {
			create(t, s, &plane.DeliveryAttempt{Key: string(status), Status: status})
		}
		keys := func(rows []*plane.DeliveryAttempt, err error) []string {
			if err != nil {
				t.Errorf("list: %v", err)
			}
			out := []string{}
			for _, r := range rows {
				out = append(out, r.Key)
			}
			slices.Sort(out)
			return out
		}
		if got := keys(s.ListRecoverable(t.Context())); !slices.Equal(got, []string{"pending", "retryable"}) {
			t.Errorf("ListRecoverable = %q", got)
		}
		if _, err := s.Claim(t.Context(), "retryable", "t", now, time.Minute); err != nil {
			t.Fatalf("Claim: %v", err)
		}
		if err := s.PutOwned(t.Context(), &plane.DeliveryAttempt{Key: "retryable", Status: plane.DeliveryDelivered}, "t"); err != nil {
			t.Fatalf("PutOwned: %v", err)
		}
		if got := keys(s.ListRecoverable(t.Context())); !slices.Equal(got, []string{"pending"}) {
			t.Errorf("ListRecoverable after a delivery = %q", got)
		}
	})

	t.Run("AWorkspaceListsItsLatestDeliveries", func(t *testing.T) {
		s := factory(t)
		list := func(workspaceID string, limit int) []string {
			t.Helper()
			rows, err := s.ListByWorkspace(t.Context(), workspaceID, limit)
			if err != nil {
				t.Fatalf("ListByWorkspace: %v", err)
			}
			out := []string{}
			for _, r := range rows {
				if r.WorkspaceID != workspaceID || r.Reply != "to "+r.Key {
					t.Errorf("ListByWorkspace(%s) returned %+v", workspaceID, r)
				}
				out = append(out, r.Key)
			}
			return out
		}
		for i, status := range []plane.DeliveryStatus{plane.DeliveryRetryable, plane.DeliveryDelivered, plane.DeliveryUnknown, plane.DeliveryPermanentFailure} {
			for _, workspaceID := range []string{"ws-a", "ws-b"} {
				key := fmt.Sprint(workspaceID, i)
				create(t, s, &plane.DeliveryAttempt{Key: key, WorkspaceID: workspaceID, Status: status, Reply: "to " + key, UpdatedAt: now.Add(time.Duration(i) * time.Second)})
			}
		}
		if got := list("ws-a", 10); !slices.Equal(got, []string{"ws-a3", "ws-a2", "ws-a1", "ws-a0"}) {
			t.Errorf("ws-a has %q, want the latest first", got)
		}
		if _, err := s.Claim(t.Context(), "ws-a0", "t", now.Add(time.Minute), time.Minute); err != nil {
			t.Fatalf("Claim: %v", err)
		}
		if got := list("ws-a", 2); !slices.Equal(got, []string{"ws-a0", "ws-a3"}) {
			t.Errorf("the two latest of ws-a after a claim are %q", got)
		}
		if got := list("ws", 10); len(got) != 0 {
			t.Errorf("a workspace without deliveries has %q", got)
		}
	})
}
