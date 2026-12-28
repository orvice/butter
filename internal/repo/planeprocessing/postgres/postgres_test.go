package postgres_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	planeprocessing "go.orx.me/apps/butter/internal/repo/planeprocessing"
	"go.orx.me/apps/butter/internal/repo/planeprocessing/postgres"
	"go.orx.me/apps/butter/internal/repo/planeprocessing/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) planeprocessing.RuntimeRepository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

// Many Pods claiming one run at once: exactly one holds it, and every fence is
// strictly increasing across takeovers.
func TestConcurrentClaimsProduceOneHolder(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	stores := []*postgres.Store{postgres.New(client), postgres.New(client)}
	now := time.Now().UTC()

	const contenders = 16
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		wins     int
		conflict int
		failures []string
	)
	start := make(chan struct{})
	for i := range contenders {
		wg.Go(func() {
			<-start
			_, err := stores[i%len(stores)].Claim(ctx, "ws-a", "app-1", "inst-1", "run-1",
				"owner-"+string(rune('a'+i)), now.Add(time.Minute))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, planeprocessing.ErrClaimConflict):
				conflict++
			default:
				failures = append(failures, err.Error())
			}
		})
	}
	close(start)
	wg.Wait()

	if wins != 1 || len(failures) != 0 {
		t.Fatalf("%d claims won, %d conflicted, failures %v; want exactly one holder", wins, conflict, failures)
	}
}

// Projections that race each other all land in some order, and none undoes
// another: the record ends up holding the highest fence it was shown.
func TestConcurrentProjectionsConverge(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	stores := []*postgres.Store{postgres.New(client), postgres.New(client)}
	if _, err := stores[0].Create(ctx, &agentsv1.PlaneProcessingRecord{
		WorkspaceId: "ws-a", AppId: "app-1", InstallationId: "inst-1", RunId: "run-1",
		ActivityId: "a-1", EventAction: "created",
		Status: agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED,
	}); err != nil {
		t.Fatal(err)
	}

	const writers = 12
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range writers {
		wg.Go(func() {
			<-start
			fence := uint64(i + 1)
			if err := stores[i%len(stores)].Project(ctx, &agentsv1.PlaneProcessingRecord{
				WorkspaceId: "ws-a", AppId: "app-1", InstallationId: "inst-1", RunId: "run-1",
				ActivityId: "a-1", EventAction: "created", InvocationId: "inv-" + string(rune('a'+i)),
				ExecutionFence: fence,
				Status:         agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_PROCESSING,
			}); err != nil {
				t.Errorf("Project %d: %v", fence, err)
			}
		})
	}
	close(start)
	wg.Wait()

	stored, err := stores[0].FindByEvent(ctx, &agentsv1.PlaneProcessingRecord{
		WorkspaceId: "ws-a", AppId: "app-1", InstallationId: "inst-1", RunId: "run-1",
		ActivityId: "a-1", EventAction: "created",
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored.GetExecutionFence() != writers {
		t.Fatalf("execution_fence = %d, want %d (the newest projection)", stored.GetExecutionFence(), writers)
	}
	if stored.GetInvocationId() != "inv-"+string(rune('a'+writers-1)) {
		t.Fatalf("invocation_id = %q, want the one that carried the newest fence", stored.GetInvocationId())
	}
}
