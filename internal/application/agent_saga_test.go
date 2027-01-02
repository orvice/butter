package application

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	agentopmemory "go.orx.me/apps/butter/internal/repo/agentop/memory"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type sagaFixture struct {
	agents      *configmemory.Store
	ops         agentoprepo.Repository
	coord       *agentOperationCoordinator
	reloadCalls atomic.Int32
	reload      func() error
}

type failingOperationRepo struct {
	agentoprepo.Repository
	failWhen func(*agentsv1.AgentOperation) bool
	err      error
}

type renewTrackingOperationRepo struct {
	agentoprepo.Repository
	renewed chan struct{}
	once    sync.Once
}

func (r *renewTrackingOperationRepo) RenewLease(ctx context.Context, workspaceID, id, leaseToken string, leaseExpiresAt time.Time) error {
	if err := r.Repository.RenewLease(ctx, workspaceID, id, leaseToken, leaseExpiresAt); err != nil {
		return err
	}
	r.once.Do(func() { close(r.renewed) })
	return nil
}

func (r *failingOperationRepo) SaveClaimed(ctx context.Context, workspaceID, leaseToken string, op *agentsv1.AgentOperation) error {
	if r.failWhen != nil && r.failWhen(op) {
		return r.err
	}
	return r.Repository.SaveClaimed(ctx, workspaceID, leaseToken, op)
}

// newSagaFixture returns a coordinator and the active agent "a".
func newSagaFixture(t *testing.T) *sagaFixture {
	t.Helper()
	fx := &sagaFixture{
		agents: configmemory.New(),
		ops:    agentopmemory.New(),
		reload: func() error { return nil },
	}
	fx.coord = newAgentOperationCoordinator(fx.agents, fx.ops, func(context.Context) error {
		fx.reloadCalls.Add(1)
		return fx.reload()
	})
	agent := llmAgent("a")
	agent.LifecycleStatus = agentActive
	if _, err := fx.agents.CreateAgent(t.Context(), wsA, agent); err != nil {
		t.Fatal(err)
	}
	return fx
}

// blockReload holds the next reload until release is closed, and closes started
// when it has begun.
func (fx *sagaFixture) blockReload() (started, release chan struct{}) {
	started, release = make(chan struct{}), make(chan struct{})
	var once sync.Once
	fx.reload = func() error {
		once.Do(func() { close(started) })
		<-release
		return nil
	}
	return started, release
}

func llmAgent(id string) *agentsv1.Agent {
	return &agentsv1.Agent{
		Name:    id,
		AgentId: id,
		Type:    agentsv1.AgentType_AGENT_TYPE_LLM,
	}
}

const wsA = "ws-a"

func TestSagaFailureThenRetryResumes(t *testing.T) {
	fx := newSagaFixture(t)
	ctx := t.Context()
	if _, err := fx.coord.RunDelete(ctx, wsA, mustGet(t, fx, "a"), ""); err != nil {
		t.Fatal(err)
	}
	fx.reload = func() error { return errors.New("runtime unavailable") }
	_, op, err := fx.coord.RunRestore(ctx, wsA, mustGet(t, fx, "a"), "")
	if err == nil {
		t.Fatal("expected reload failure")
	}
	if op.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED {
		t.Fatalf("want FAILED, got %v", op.GetStatus())
	}
	if got := mustGet(t, fx, "a").GetLifecycleStatus(); got != agentDeleted {
		t.Fatalf("the failed restoration left the agent %v", got)
	}

	fx.reload = func() error { return nil }
	agent, retried, err := fx.coord.Retry(ctx, wsA, op.GetId())
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if agent.GetLifecycleStatus() != agentActive {
		t.Fatalf("want ACTIVE after retry, got %v", agent.GetLifecycleStatus())
	}
	if retried.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED || retried.GetAttemptCount() != 2 {
		t.Fatalf("the retried operation is %v", retried)
	}

	// A retry of what is done does nothing.
	reloads := fx.reloadCalls.Load()
	if _, _, err := fx.coord.Retry(ctx, wsA, op.GetId()); err != nil || fx.reloadCalls.Load() != reloads {
		t.Fatalf("Retry again: %v, with %d more reloads", err, fx.reloadCalls.Load()-reloads)
	}
}

func TestSagaRejectsOperationIDReusedForDifferentRequest(t *testing.T) {
	fx := newSagaFixture(t)
	if _, err := fx.coord.RunDelete(t.Context(), wsA, mustGet(t, fx, "a"), "same-op"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	_, _, err := fx.coord.RunRestore(t.Context(), wsA, mustGet(t, fx, "a"), "same-op")
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("want InvalidArgument for mismatched replay, got %v", err)
	}
}

func TestSagaConcurrentReplayDoesNotRepeatAStep(t *testing.T) {
	fx := newSagaFixture(t)
	started, release := fx.blockReload()
	agent := mustGet(t, fx, "a")

	first := make(chan error, 1)
	go func() {
		_, err := fx.coord.RunDelete(context.Background(), wsA, agent, "concurrent-op")
		first <- err
	}()
	<-started

	type result struct {
		op  *agentsv1.AgentOperation
		err error
	}
	second := make(chan result, 1)
	go func() {
		op, err := fx.coord.RunDelete(context.Background(), wsA, agent, "concurrent-op")
		second <- result{op: op, err: err}
	}()
	select {
	case got := <-second:
		if got.err != nil {
			t.Fatalf("concurrent replay: %v", got.err)
		}
		if got.op.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING {
			t.Fatalf("replay status = %v, want RUNNING", got.op.GetStatus())
		}
	case <-time.After(time.Second):
		t.Fatal("concurrent replay blocked behind the active step")
	}
	if n := fx.reloadCalls.Load(); n != 1 {
		t.Fatalf("reloads = %d, want 1", n)
	}

	close(release)
	if err := <-first; err != nil {
		t.Fatalf("first delete: %v", err)
	}
}

func TestSagaExecute_HeartbeatsPreventStaleTakeover(t *testing.T) {
	fx := newSagaFixture(t)
	tracking := &renewTrackingOperationRepo{Repository: fx.ops, renewed: make(chan struct{})}
	fx.coord.ops = tracking
	fx.coord.leaseDuration = time.Minute
	fx.coord.leaseHeartbeatInterval = 20 * time.Millisecond

	base := time.Unix(1_700_000_000, 0)
	var nowNanos atomic.Int64
	nowNanos.Store(base.UnixNano())
	fx.coord.now = func() time.Time { return time.Unix(0, nowNanos.Load()) }
	started, release := fx.blockReload()
	agent := mustGet(t, fx, "a")

	first := make(chan error, 1)
	go func() {
		_, err := fx.coord.RunDelete(context.Background(), wsA, agent, "heartbeat-op")
		first <- err
	}()
	<-started

	// Move the logical clock beyond the original lease. The heartbeat must
	// renew against the new time before a retry attempts to claim the operation.
	nowNanos.Store(base.Add(2 * time.Minute).UnixNano())
	select {
	case <-tracking.renewed:
	case <-time.After(time.Second):
		t.Fatal("operation lease was not renewed")
	}

	_, op, err := fx.coord.Retry(context.Background(), wsA, "heartbeat-op")
	if err != nil {
		t.Fatalf("concurrent retry: %v", err)
	}
	if op.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING {
		t.Fatalf("retry status = %v, want RUNNING", op.GetStatus())
	}
	if n := fx.reloadCalls.Load(); n != 1 {
		t.Fatalf("reloads = %d, want 1", n)
	}

	close(release)
	if err := <-first; err != nil {
		t.Fatalf("first delete: %v", err)
	}
}

func TestSagaExecute_SurfacesFailurePersistenceError(t *testing.T) {
	fx := newSagaFixture(t)
	fx.coord.ops = &failingOperationRepo{
		Repository: fx.ops,
		err:        errors.New("operation store unavailable"),
		failWhen: func(op *agentsv1.AgentOperation) bool {
			return op.GetStatus() == agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED
		},
	}
	fx.reload = func() error { return errors.New("runtime unavailable") }

	_, err := fx.coord.RunDelete(t.Context(), wsA, mustGet(t, fx, "a"), "persist-failure")
	if err == nil || !strings.Contains(err.Error(), "operation store unavailable") {
		t.Fatalf("want persistence error to be surfaced, got %v", err)
	}
}

func TestSagaDeleteAndRestore(t *testing.T) {
	fx := newSagaFixture(t)
	ctx := t.Context()

	op, err := fx.coord.RunDelete(ctx, wsA, mustGet(t, fx, "a"), "")
	if err != nil {
		t.Fatalf("RunDelete: %v", err)
	}
	if op.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED {
		t.Fatalf("want SUCCEEDED, got %v", op.GetStatus())
	}
	if stored := mustGet(t, fx, "a"); stored.GetLifecycleStatus() != agentDeleted || stored.GetDeletedAt() == nil {
		t.Fatalf("the deleted agent is %v", stored)
	}

	agent, op, err := fx.coord.RunRestore(ctx, wsA, mustGet(t, fx, "a"), "")
	if err != nil {
		t.Fatalf("RunRestore: %v", err)
	}
	if op.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED {
		t.Fatalf("want SUCCEEDED, got %v", op.GetStatus())
	}
	if agent.GetLifecycleStatus() != agentActive || agent.GetDeletedAt() != nil {
		t.Fatalf("the restored agent is %v", agent)
	}
}

func mustGet(t *testing.T, fx *sagaFixture, id string) *agentsv1.Agent {
	t.Helper()
	a, err := fx.agents.GetAgent(context.Background(), wsA, id)
	if err != nil {
		t.Fatalf("GetAgent %q: %v", id, err)
	}
	return a
}
