package postgres_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/linearprocessing"
	"go.orx.me/apps/butter/internal/repo/linearprocessing/postgres"
	"go.orx.me/apps/butter/internal/repo/linearprocessing/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) linearprocessing.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

// Many workers claiming one redelivery at once: exactly one may run the Agent.
func TestConcurrentClaimsProduceOneAgentRun(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	stores := []*postgres.Store{postgres.New(client), postgres.New(client)}
	now := time.Now().UTC()

	const contenders = 16
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		runs     int
		inFlight int
		failures []string
	)
	start := make(chan struct{})
	for i := range contenders {
		wg.Go(func() {
			<-start
			record := &agentsv1.LinearProcessingRecord{WorkspaceId: "ws-a", AppId: "app-1", DeliveryId: "d-1",
				Status: agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_RECEIVED}
			_, action, err := stores[i%len(stores)].Claim(ctx, record, "lease-"+string(rune('a'+i)), now, now.Add(time.Minute))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, linearprocessing.ErrInProgress):
				inFlight++
			case err != nil:
				failures = append(failures, err.Error())
			case action == linearprocessing.ClaimRunAgent:
				runs++
			default:
				failures = append(failures, "claim succeeded without the Agent action")
			}
		})
	}
	close(start)
	wg.Wait()

	if runs != 1 || len(failures) != 0 {
		t.Fatalf("%d claims may run the Agent, %d were told it is held, failures %v; want exactly one runner", runs, inFlight, failures)
	}
	records, err := stores[0].List(ctx, linearprocessing.Filter{WorkspaceID: "ws-a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].GetAttempts() != 1 {
		t.Fatalf("records = %d, attempts = %d; want one record at attempt 1", len(records), records[0].GetAttempts())
	}
}

// A record past its retention is hidden from reads and deleted by the janitor.
func TestExpiredRecordsAreHiddenThenDeleted(t *testing.T) {
	ctx := t.Context()
	client, db := pgtest.New(t)
	store := postgres.New(client)
	now := time.Now().UTC()
	record, _, err := store.Claim(ctx, &agentsv1.LinearProcessingRecord{WorkspaceId: "ws-a", AppId: "app-1", DeliveryId: "d-1",
		Status: agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_RECEIVED}, "lease-a", now, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE linear_processing_records SET expires_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, "ws-a", record.GetId()); !errors.Is(err, linearprocessing.ErrNotFound) {
		t.Errorf("Get of an expired record = %v, want ErrNotFound", err)
	}
	if listed, err := store.List(ctx, linearprocessing.Filter{WorkspaceID: "ws-a"}); err != nil || len(listed) != 0 {
		t.Errorf("List = %d records, %v; want none", len(listed), err)
	}
	if _, err := pgplumbing.NewJanitor(db, postgres.CleanupTasks()...).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := db.QueryRow("SELECT count(*) FROM linear_processing_records").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d rows after the cleanup, %v; want 0", left, err)
	}
}
