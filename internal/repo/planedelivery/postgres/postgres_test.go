package postgres_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/planedelivery/postgres"
	"go.orx.me/apps/butter/internal/repo/planedelivery/repotest"
	plane "go.orx.me/apps/butter/internal/runtime/plane"
)

func TestPostgresStoreConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) plane.DeliveryStore {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

func stage(t *testing.T, store *postgres.Store, key string) {
	t.Helper()
	if err := store.Create(t.Context(), &plane.DeliveryAttempt{
		Key: key, Reply: "the answer", Status: plane.DeliveryRetryable,
		Event:       &plane.Event{WorkspaceID: "ws-a", AppID: "app-1", InstallationID: "inst-1", AgentRunID: "run-1", ActivityID: "a-1"},
		WorkspaceID: "ws-a", AppID: "app-1", InstallationID: "inst-1", UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Create(%s): %v", key, err)
	}
}

// Many Pods recovering one reply at once: exactly one may send it.
func TestConcurrentClaimsProduceOneSender(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	stores := []*postgres.Store{postgres.New(client), postgres.New(client)}
	stage(t, stores[0], "k-1")
	now := time.Now().UTC()

	const contenders = 16
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		wins     int
		inFlight int
		failures []string
	)
	start := make(chan struct{})
	for i := range contenders {
		wg.Go(func() {
			<-start
			_, err := stores[i%len(stores)].Claim(ctx, "k-1", "token-"+string(rune('a'+i)), now, time.Minute)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, plane.ErrDeliveryInProgress):
				inFlight++
			default:
				failures = append(failures, err.Error())
			}
		})
	}
	close(start)
	wg.Wait()

	if wins != 1 || len(failures) != 0 {
		t.Fatalf("%d claims won, %d were told it is in flight, failures %v; want exactly one sender", wins, inFlight, failures)
	}
	// The attempt count agrees with the one lease that was taken.
	stored, err := stores[0].Get(ctx, "k-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Attempts != 1 || stored.Status != plane.DeliveryPending {
		t.Fatalf("stored = %+v; want one attempt, PENDING", stored)
	}
}

// Retention deletes a settled record and never touches an unsettled one,
// because an unsettled record is the only copy of a reply nobody has sent.
func TestRetentionSparesUnsentReplies(t *testing.T) {
	ctx := t.Context()
	client, db := pgtest.New(t)
	store := postgres.New(client)
	for key, status := range map[string]plane.DeliveryStatus{
		"delivered": plane.DeliveryDelivered,
		"pending":   plane.DeliveryPending,
		"retryable": plane.DeliveryRetryable,
		"permanent": plane.DeliveryPermanentFailure,
		"fresh":     plane.DeliveryDelivered,
	} {
		if err := store.Create(ctx, &plane.DeliveryAttempt{
			Key: key, Reply: key, Status: status, WorkspaceID: "ws-a",
			Event: &plane.Event{WorkspaceID: "ws-a"}, UpdatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("Create(%s): %v", key, err)
		}
	}
	// Everything but "fresh" is past the retention window.
	if _, err := db.Exec(`UPDATE plane_reply_deliveries SET updated_at = now() - interval '31 days' WHERE id <> 'fresh'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pgplumbing.NewJanitor(db, postgres.CleanupTasks()...).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := db.QueryRow(`SELECT string_agg(id, ' ' ORDER BY id) FROM plane_reply_deliveries`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	// The settled rows aged out; the two unsent ones and the fresh one stayed.
	if left != "fresh pending retryable" {
		t.Fatalf("rows left = %q, want %q", left, "fresh pending retryable")
	}
}
