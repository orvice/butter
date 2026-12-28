package postgres_test

import (
	"sync"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/agentop"
	"go.orx.me/apps/butter/internal/repo/agentop/postgres"
	"go.orx.me/apps/butter/internal/repo/agentop/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) agentop.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

// One operation, many Pods retrying it at once: exactly one wins the claim, and
// every loser is told the lease is held rather than being handed it too.
func TestConcurrentClaimsProduceOneWinner(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	// Two stores over the same database stand in for two Pods.
	stores := []*postgres.Store{postgres.New(client), postgres.New(client)}
	now := time.Now().UTC()
	op := &agentsv1.AgentOperation{Id: "op-1", WorkspaceId: "ws-a", AgentId: "agent-1",
		Type: agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_CREATE, Status: agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING}
	if err := stores[0].Create(ctx, "ws-a", op); err != nil {
		t.Fatal(err)
	}

	const contenders = 16
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		wins   int
		errors = map[string]int{}
	)
	start := make(chan struct{})
	for i := range contenders {
		wg.Go(func() {
			<-start
			token := "lease-" + string(rune('a'+i))
			_, err := stores[i%len(stores)].Claim(ctx, "ws-a", "op-1", token, now, now.Add(time.Minute))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case err == agentop.ErrInProgress:
				errors["in progress"]++
			default:
				errors[err.Error()]++
			}
		})
	}
	close(start)
	wg.Wait()

	if wins != 1 {
		t.Fatalf("%d claims won, want exactly 1 (losers: %v)", wins, errors)
	}
	stored, err := stores[0].Get(ctx, "ws-a", "op-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING || stored.GetAttemptCount() != 1 {
		t.Fatalf("stored = status %v at attempt %d; want one RUNNING attempt", stored.GetStatus(), stored.GetAttemptCount())
	}
}

// A lapsed lease is taken over by the next claimer, and the executor it
// replaced can no longer write.
func TestLapsedLeaseIsReclaimedAndTheOldExecutorIsFenced(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	store := postgres.New(client)
	now := time.Now().UTC()
	op := &agentsv1.AgentOperation{Id: "op-1", WorkspaceId: "ws-a", AgentId: "agent-1",
		Type: agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_CREATE, Status: agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING}
	if err := store.Create(ctx, "ws-a", op); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(ctx, "ws-a", "op-1", "lease-a", now, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	// The first executor is still running when its lease lapses.
	later := now.Add(2 * time.Second)
	if _, err := store.Claim(ctx, "ws-a", "op-1", "lease-b", later, later.Add(time.Minute)); err != nil {
		t.Fatalf("claim after the lease lapsed: %v", err)
	}
	// Its late write is refused rather than applied over the new holder's.
	late := &agentsv1.AgentOperation{Id: "op-1", WorkspaceId: "ws-a", AgentId: "agent-1",
		Type: agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_CREATE, Status: agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED, Error: "late"}
	if err := store.SaveClaimed(ctx, "ws-a", "lease-a", late); err != agentop.ErrLeaseLost {
		t.Fatalf("late SaveClaimed = %v, want ErrLeaseLost", err)
	}
	stored, err := store.Get(ctx, "ws-a", "op-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING || stored.GetError() != "" {
		t.Fatalf("stored = %+v; the late write must not have landed", stored)
	}
}
