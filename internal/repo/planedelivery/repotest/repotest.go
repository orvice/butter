// Package repotest is a conformance suite every plane.DeliveryStore
// implementation must pass.
package repotest

import (
	"errors"
	"testing"
	"time"

	plane "go.orx.me/apps/butter/internal/runtime/plane"
)

// Factory builds a fresh, empty store per test.
type Factory func(t *testing.T) plane.DeliveryStore

const lease = 2 * time.Minute

func event() *plane.Event {
	return &plane.Event{
		WorkspaceID: "ws-a", AppID: "app-1", InstallationID: "inst-1",
		AgentRunID: "run-1", ActivityID: "a-1", DeliveryID: "d-1", BotUserID: "bot-1",
		Raw: []byte(`{"id":"a-1"}`),
	}
}

// staged creates a RETRYABLE record, the state Stage leaves behind.
func staged(t *testing.T, store plane.DeliveryStore, key, reply string) *plane.DeliveryAttempt {
	t.Helper()
	e := event()
	row := &plane.DeliveryAttempt{
		Key: key, Event: e, Reply: reply, Status: plane.DeliveryRetryable,
		WorkspaceID: e.WorkspaceID, AppID: e.AppID, InstallationID: e.InstallationID,
		UpdatedAt: time.Now().UTC(),
	}
	if err := store.Create(t.Context(), row); err != nil {
		t.Fatalf("Create: %v", err)
	}
	return row
}

// Run exercises the conformance suite.
func Run(t *testing.T, factory Factory) {
	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("AStagedReplySurvivesARoundTrip", func(t *testing.T) {
		store := factory(t)
		ctx := t.Context()
		staged(t, store, "k-1", "the answer")
		got, err := store.Get(ctx, "k-1")
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got.Reply != "the answer" || got.Status != plane.DeliveryRetryable {
			t.Fatalf("got = %+v; want the staged reply, retryable", got)
		}
		if got.Event == nil || got.Event.ActivityID != "a-1" || got.Event.BotUserID != "bot-1" || string(got.Event.Raw) != `{"id":"a-1"}` {
			t.Fatalf("event = %+v; want the frozen event", got.Event)
		}
		if got.WorkspaceID != "ws-a" || got.AppID != "app-1" || got.InstallationID != "inst-1" {
			t.Fatalf("got = %+v; want the workspace, App and installation", got)
		}
		if _, err := store.Get(ctx, "missing"); !errors.Is(err, plane.ErrDeliveryNotFound) {
			t.Fatalf("Get of a missing key = %v, want ErrDeliveryNotFound", err)
		}
	})

	t.Run("AKeyIsStagedOnce", func(t *testing.T) {
		store := factory(t)
		ctx := t.Context()
		staged(t, store, "k-1", "the answer")
		duplicate := &plane.DeliveryAttempt{Key: "k-1", Event: event(), Reply: "another", Status: plane.DeliveryRetryable}
		if err := store.Create(ctx, duplicate); !errors.Is(err, plane.ErrDeliveryAlreadyExists) {
			t.Fatalf("second Create = %v, want ErrDeliveryAlreadyExists", err)
		}
	})

	t.Run("OnlyARetryableRecordWithALapsedLeaseIsClaimed", func(t *testing.T) {
		store := factory(t)
		ctx := t.Context()
		staged(t, store, "k-1", "the answer")
		claimed, err := store.Claim(ctx, "k-1", "token-a", now, lease)
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		if claimed.Status != plane.DeliveryPending || claimed.Attempts != 1 || claimed.ClaimToken != "token-a" {
			t.Fatalf("claimed = %+v; want PENDING at attempt 1 under token-a", claimed)
		}
		// While the lease holds, nobody else may send it.
		if _, err := store.Claim(ctx, "k-1", "token-b", now.Add(time.Second), lease); !errors.Is(err, plane.ErrDeliveryInProgress) {
			t.Fatalf("Claim during a live lease = %v, want ErrDeliveryInProgress", err)
		}
		// Neither may a record that is no longer retryable.
		delivered := *claimed
		delivered.Status = plane.DeliveryDelivered
		delivered.ClaimToken = ""
		delivered.LeaseUntil = nil
		if err := store.PutOwned(ctx, &delivered, "token-a"); err != nil {
			t.Fatalf("PutOwned: %v", err)
		}
		if _, err := store.Claim(ctx, "k-1", "token-b", now.Add(2*lease), lease); !errors.Is(err, plane.ErrDeliveryInProgress) {
			t.Fatalf("Claim of a delivered record = %v, want ErrDeliveryInProgress", err)
		}
	})

	t.Run("ALapsedLeaseIsClaimedAgain", func(t *testing.T) {
		store := factory(t)
		ctx := t.Context()
		staged(t, store, "k-1", "the answer")
		if _, err := store.Claim(ctx, "k-1", "token-a", now, time.Minute); err != nil {
			t.Fatalf("first Claim: %v", err)
		}
		// The first sender's lease runs out with the record still PENDING; the
		// publisher then marks it RETRYABLE again (the ambiguous case).
		row, err := store.Get(ctx, "k-1")
		if err != nil {
			t.Fatal(err)
		}
		before := *row
		row.Status = plane.DeliveryRetryable
		row.ClaimToken = ""
		row.LeaseUntil = nil
		row.UpdatedAt = now.Add(2 * time.Minute)
		if err := store.CompareAndSwap(ctx, &before, row); err != nil {
			t.Fatalf("CompareAndSwap: %v", err)
		}
		again, err := store.Claim(ctx, "k-1", "token-b", now.Add(3*time.Minute), lease)
		if err != nil {
			t.Fatalf("Claim after the lease lapsed: %v", err)
		}
		if again.Attempts != 2 || again.ClaimToken != "token-b" {
			t.Fatalf("re-claim = %+v; want attempt 2 under token-b", again)
		}
	})

	t.Run("AWriteIsFencedOnTheClaimToken", func(t *testing.T) {
		store := factory(t)
		ctx := t.Context()
		staged(t, store, "k-1", "the answer")
		claimed, err := store.Claim(ctx, "k-1", "token-a", now, lease)
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		claimed.Status = plane.DeliveryDelivered
		claimed.ClaimToken = ""
		claimed.LeaseUntil = nil
		if err := store.PutOwned(ctx, claimed, "stale"); !errors.Is(err, plane.ErrDeliveryLeaseLost) {
			t.Fatalf("PutOwned by a stranger = %v, want ErrDeliveryLeaseLost", err)
		}
		if err := store.PutOwned(ctx, claimed, "token-a"); err != nil {
			t.Fatalf("PutOwned by the holder: %v", err)
		}
		stored, err := store.Get(ctx, "k-1")
		if err != nil || stored.Status != plane.DeliveryDelivered {
			t.Fatalf("stored = %+v, %v; want DELIVERED", stored, err)
		}
	})

	t.Run("CompareAndSwapNeedsTheObservedState", func(t *testing.T) {
		store := factory(t)
		ctx := t.Context()
		staged(t, store, "k-1", "the answer")
		observed, err := store.Get(ctx, "k-1")
		if err != nil {
			t.Fatal(err)
		}
		before := *observed
		after := *observed
		after.Status = plane.DeliveryUnknown
		after.LastError = "ambiguous"
		after.UpdatedAt = now
		if err := store.CompareAndSwap(ctx, &before, &after); err != nil {
			t.Fatalf("CompareAndSwap: %v", err)
		}
		// The same observation is now stale, so the swap is refused.
		if err := store.CompareAndSwap(ctx, &before, &after); !errors.Is(err, plane.ErrDeliveryInProgress) {
			t.Fatalf("repeated CompareAndSwap = %v, want ErrDeliveryInProgress", err)
		}
	})

	t.Run("RecoverableListsOnlyWhatIsStillWaiting", func(t *testing.T) {
		store := factory(t)
		ctx := t.Context()
		for key, status := range map[string]plane.DeliveryStatus{
			"pending":    plane.DeliveryPending,
			"retryable":  plane.DeliveryRetryable,
			"delivered":  plane.DeliveryDelivered,
			"permanent":  plane.DeliveryPermanentFailure,
			"unknown":    plane.DeliveryUnknown,
		} {
			row := &plane.DeliveryAttempt{Key: key, Event: event(), Reply: key, Status: status, UpdatedAt: now}
			if err := store.Create(ctx, row); err != nil {
				t.Fatalf("Create(%s): %v", key, err)
			}
		}
		recoverable, err := store.ListRecoverable(ctx)
		if err != nil {
			t.Fatalf("ListRecoverable: %v", err)
		}
		got := map[string]bool{}
		for _, row := range recoverable {
			got[row.Key] = true
		}
		if len(got) != 2 || !got["pending"] || !got["retryable"] {
			t.Fatalf("ListRecoverable = %v; want exactly the pending and retryable rows", got)
		}
	})

	t.Run("PutReplacesARecordWhomeverHoldsIt", func(t *testing.T) {
		store := factory(t)
		ctx := t.Context()
		staged(t, store, "k-1", "the answer")
		replacement := &plane.DeliveryAttempt{
			Key: "k-1", Event: event(), Reply: "recovered", Status: plane.DeliveryRetryable,
			WorkspaceID: "ws-a", AppID: "app-1", InstallationID: "inst-1", UpdatedAt: now,
		}
		if err := store.Put(ctx, replacement); err != nil {
			t.Fatalf("Put: %v", err)
		}
		got, err := store.Get(ctx, "k-1")
		if err != nil || got.Reply != "recovered" {
			t.Fatalf("got = %+v, %v; want the replacement", got, err)
		}
	})
}
