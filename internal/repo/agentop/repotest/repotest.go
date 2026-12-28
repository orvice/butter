// Package repotest is a conformance suite every agentop.Repository
// implementation must pass.
package repotest

import (
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/agentop"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Factory builds a fresh, empty repository per test.
type Factory func(t *testing.T) agentop.Repository

const leaseLength = time.Minute

func operation(id, workspaceID string, status agentsv1.AgentOperationStatus, createdAt time.Time) *agentsv1.AgentOperation {
	return &agentsv1.AgentOperation{
		Id:          id,
		WorkspaceId: workspaceID,
		AgentId:     "agent-" + id,
		Type:        agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_CREATE,
		Status:      status,
		CreatedAt:   timestamppb.New(createdAt),
	}
}

// Run exercises the conformance suite against the factory's repository.
func Run(t *testing.T, factory Factory) {
	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("CreatedOperationIsReadableOnlyInItsWorkspace", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		op := operation("op-1", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, now)
		if err := repo.Create(ctx, "ws-a", op); err != nil {
			t.Fatalf("Create: %v", err)
		}
		got, err := repo.Get(ctx, "ws-a", "op-1")
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got.GetId() != "op-1" || got.GetAgentId() != "agent-op-1" || got.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING {
			t.Fatalf("Get = %+v; want the stored operation", got)
		}
		if _, err := repo.Get(ctx, "ws-b", "op-1"); !errors.Is(err, agentop.ErrNotFound) {
			t.Fatalf("cross-workspace Get = %v, want ErrNotFound", err)
		}
		if err := repo.Create(ctx, "ws-a", op); !errors.Is(err, agentop.ErrAlreadyExists) {
			t.Fatalf("duplicate Create = %v, want ErrAlreadyExists", err)
		}
	})

	t.Run("TheSameOperationIDMayExistInTwoWorkspaces", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		for _, ws := range []string{"ws-a", "ws-b"} {
			if err := repo.Create(ctx, ws, operation("shared", ws, agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, now)); err != nil {
				t.Fatalf("Create(%s): %v", ws, err)
			}
		}
		for _, ws := range []string{"ws-a", "ws-b"} {
			got, err := repo.Get(ctx, ws, "shared")
			if err != nil || got.GetWorkspaceId() != ws {
				t.Fatalf("Get(%s) = %+v, %v", ws, got, err)
			}
		}
	})

	t.Run("ClaimTakesALapsedLeaseAndRefusesALiveOne", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		if err := repo.Create(ctx, "ws-a", operation("op-1", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, now)); err != nil {
			t.Fatalf("Create: %v", err)
		}
		first, err := repo.Claim(ctx, "ws-a", "op-1", "lease-a", now, now.Add(leaseLength))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		if first.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING || first.GetAttemptCount() != 1 {
			t.Fatalf("first claim = %+v; want RUNNING at attempt 1", first)
		}
		if _, err := repo.Claim(ctx, "ws-a", "op-1", "lease-b", now.Add(time.Second), now.Add(leaseLength)); !errors.Is(err, agentop.ErrInProgress) {
			t.Fatalf("Claim during a live lease = %v, want ErrInProgress", err)
		}
		// Once the lease lapses the operation is claimable again.
		again, err := repo.Claim(ctx, "ws-a", "op-1", "lease-b", now.Add(2*leaseLength), now.Add(3*leaseLength))
		if err != nil {
			t.Fatalf("Claim after the lease lapsed: %v", err)
		}
		if again.GetAttemptCount() != 2 {
			t.Fatalf("attempt_count = %d, want 2", again.GetAttemptCount())
		}
		// The replaced executor may no longer renew or save.
		if err := repo.RenewLease(ctx, "ws-a", "op-1", "lease-a", now.Add(4*leaseLength)); !errors.Is(err, agentop.ErrLeaseLost) {
			t.Fatalf("stale RenewLease = %v, want ErrLeaseLost", err)
		}
		again.Status = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED
		if err := repo.SaveClaimed(ctx, "ws-a", "lease-a", again); !errors.Is(err, agentop.ErrLeaseLost) {
			t.Fatalf("stale SaveClaimed = %v, want ErrLeaseLost", err)
		}
	})

	t.Run("AFinishedOperationIsNeverClaimedAgain", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		if err := repo.Create(ctx, "ws-a", operation("op-1", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, now)); err != nil {
			t.Fatalf("Create: %v", err)
		}
		claimed, err := repo.Claim(ctx, "ws-a", "op-1", "lease-a", now, now.Add(leaseLength))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		claimed.Status = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED
		if err := repo.SaveClaimed(ctx, "ws-a", "lease-a", claimed); err != nil {
			t.Fatalf("SaveClaimed: %v", err)
		}
		if _, err := repo.Claim(ctx, "ws-a", "op-1", "lease-b", now.Add(2*leaseLength), now.Add(3*leaseLength)); !errors.Is(err, agentop.ErrCompleted) {
			t.Fatalf("Claim of a succeeded operation = %v, want ErrCompleted", err)
		}
	})

	t.Run("AFailedOperationIsClaimableAgain", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		if err := repo.Create(ctx, "ws-a", operation("op-1", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED, now)); err != nil {
			t.Fatalf("Create: %v", err)
		}
		claimed, err := repo.Claim(ctx, "ws-a", "op-1", "lease-a", now, now.Add(leaseLength))
		if err != nil {
			t.Fatalf("Claim of a failed operation: %v", err)
		}
		if claimed.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING {
			t.Fatalf("status = %v, want RUNNING", claimed.GetStatus())
		}
	})

	t.Run("RenewAndSaveAreFencedOnTheLease", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		if err := repo.Create(ctx, "ws-a", operation("op-1", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, now)); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if _, err := repo.Claim(ctx, "ws-a", "op-1", "lease-a", now, now.Add(leaseLength)); err != nil {
			t.Fatalf("Claim: %v", err)
		}
		if err := repo.RenewLease(ctx, "ws-a", "op-1", "lease-a", now.Add(2*leaseLength)); err != nil {
			t.Fatalf("RenewLease: %v", err)
		}
		progress := operation("op-1", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING, now)
		progress.AttemptCount = 1
		progress.Error = "step one done"
		if err := repo.SaveClaimed(ctx, "ws-a", "lease-a", progress); err != nil {
			t.Fatalf("SaveClaimed: %v", err)
		}
		stored, err := repo.Get(ctx, "ws-a", "op-1")
		if err != nil || stored.GetError() != "step one done" {
			t.Fatalf("stored = %+v, %v; want the saved progress", stored, err)
		}
		if err := repo.SaveClaimed(ctx, "ws-a", "lease-b", progress); !errors.Is(err, agentop.ErrLeaseLost) {
			t.Fatalf("SaveClaimed by a stranger = %v, want ErrLeaseLost", err)
		}
	})

	t.Run("ListIsWorkspaceScopedFilteredAndPaginated", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		base := time.Date(2026, 6, 13, 10, 0, 0, 0, time.UTC)
		for i, id := range []string{"oldest", "middle", "newest"} {
			if err := repo.Create(ctx, "ws-a", operation(id, "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, base.Add(time.Duration(i)*time.Hour))); err != nil {
				t.Fatalf("Create(%s): %v", id, err)
			}
		}
		if err := repo.Create(ctx, "ws-b", operation("other", "ws-b", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, base)); err != nil {
			t.Fatalf("Create(ws-b): %v", err)
		}

		page, next, err := repo.List(ctx, "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED, 2, "")
		if err != nil {
			t.Fatalf("List page 1: %v", err)
		}
		if len(page) != 2 || page[0].GetId() != "newest" || page[1].GetId() != "middle" {
			t.Fatalf("page 1 = %v; want [newest middle]", ids(page))
		}
		if next == "" {
			t.Fatal("next token is empty, want another page")
		}
		page, next, err = repo.List(ctx, "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED, 2, next)
		if err != nil {
			t.Fatalf("List page 2: %v", err)
		}
		if len(page) != 1 || page[0].GetId() != "oldest" {
			t.Fatalf("page 2 = %v; want [oldest]", ids(page))
		}
		if next != "" {
			t.Fatalf("next token = %q, want empty", next)
		}
		if _, _, err := repo.List(ctx, "ws-b", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED, 0, ""); err != nil {
			t.Fatalf("List(ws-b): %v", err)
		}
		none, _, err := repo.List(ctx, "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED, 0, "")
		if err != nil || len(none) != 0 {
			t.Fatalf("List by another status = %d, %v; want 0", len(none), err)
		}
	})
}

func ids(ops []*agentsv1.AgentOperation) []string {
	out := make([]string, len(ops))
	for i, op := range ops {
		out[i] = op.GetId()
	}
	return out
}
