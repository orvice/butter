// Package repotest is a conformance suite for agentop.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Run executes the conformance suite; factory returns a fresh, empty repository.
func Run(t *testing.T, factory func(t *testing.T) agentoprepo.Repository) {
	for _, tc := range []struct {
		name string
		test func(*testing.T, agentoprepo.Repository)
	}{
		{"SaveGet", testSaveGet},
		{"AllowsSameIDAcrossWorkspaces", testAllowsSameIDAcrossWorkspaces},
		{"SaveIsSnapshot", testSaveIsSnapshot},
		{"ListFilterAndOrder", testListFilterAndOrder},
		{"ListPagination", testListPagination},
		{"ClaimPreventsConcurrentExecutor", testClaimPreventsConcurrentExecutor},
		{"EveryFieldRoundTrips", testEveryFieldRoundTrips},
		{"CreateIsExclusive", testCreateIsExclusive},
		{"OneOfManyClaimsWins", testOneOfManyClaimsWins},
		{"OnlyTheHolderSaves", testOnlyTheHolderSaves},
		{"ClaimingByState", testClaimingByState},
		{"TiesAreOrderedByID", testTiesAreOrderedByID},
		{"DeleteForAgent", testDeleteForAgent},
	} {
		t.Run(tc.name, func(t *testing.T) { tc.test(t, factory(t)) })
	}
}

func op(id, ws string, status agentsv1.AgentOperationStatus, createdUnix int64) *agentsv1.AgentOperation {
	return &agentsv1.AgentOperation{
		Id:          id,
		WorkspaceId: ws,
		AgentId:     "agent-" + id,
		Type:        agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_CREATE,
		Status:      status,
		CreatedAt:   timestamppb.New(time.Unix(createdUnix, 0)),
	}
}

func itoa(i int64) string { return strconv.FormatInt(i, 10) }

func testSaveGet(t *testing.T, r agentoprepo.Repository) {
	ctx := t.Context()
	want := op("1", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING, 100)
	if err := r.Create(ctx, "ws-a", want); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := r.Get(ctx, "ws-a", "1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.GetId() != "1" || got.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING {
		t.Fatalf("unexpected op: %+v", got)
	}

	// Cross-workspace isolation.
	if _, err := r.Get(ctx, "ws-b", "1"); err != agentoprepo.ErrNotFound {
		t.Fatalf("cross-workspace Get: want ErrNotFound, got %v", err)
	}
	if _, err := r.Get(ctx, "ws-a", "missing"); err != agentoprepo.ErrNotFound {
		t.Fatalf("missing Get: want ErrNotFound, got %v", err)
	}
}

func testAllowsSameIDAcrossWorkspaces(t *testing.T, r agentoprepo.Repository) {
	ctx := t.Context()

	for _, ws := range []string{"ws-a", "ws-b"} {
		if err := r.Create(ctx, ws, op("shared-id", ws, agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, 100)); err != nil {
			t.Fatalf("Create(%s): %v", ws, err)
		}
	}

	for _, ws := range []string{"ws-a", "ws-b"} {
		got, err := r.Get(ctx, ws, "shared-id")
		if err != nil {
			t.Fatalf("Get(%s): %v", ws, err)
		}
		if got.GetWorkspaceId() != ws {
			t.Fatalf("Get(%s) returned workspace %q", ws, got.GetWorkspaceId())
		}
	}
}

func testSaveIsSnapshot(t *testing.T, r agentoprepo.Repository) {
	ctx := t.Context()
	in := op("1", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, 100)
	if err := r.Create(ctx, "ws-a", in); err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Mutating the input after Save must not affect stored state.
	in.Status = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED
	got, _ := r.Get(ctx, "ws-a", "1")
	if got.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING {
		t.Fatalf("stored op was mutated through the input pointer: %v", got.GetStatus())
	}
}

func testListFilterAndOrder(t *testing.T, r agentoprepo.Repository) {
	ctx := t.Context()
	_ = r.Create(ctx, "ws-a", op("1", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED, 100))
	_ = r.Create(ctx, "ws-a", op("2", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED, 200))
	_ = r.Create(ctx, "ws-a", op("3", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED, 300))
	_ = r.Create(ctx, "ws-b", op("4", "ws-b", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED, 400))

	// All in ws-a, newest first.
	all, next, err := r.List(ctx, "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED, 20, "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if next != "" {
		t.Fatalf("unexpected next token %q", next)
	}
	if len(all) != 3 || all[0].GetId() != "3" || all[2].GetId() != "1" {
		t.Fatalf("unexpected order/count: %v", ids(all))
	}

	// Status filter.
	failed, _, _ := r.List(ctx, "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED, 20, "")
	if len(failed) != 1 || failed[0].GetId() != "2" {
		t.Fatalf("status filter: %v", ids(failed))
	}
}

func testListPagination(t *testing.T, r agentoprepo.Repository) {
	ctx := t.Context()
	for i := int64(1); i <= 5; i++ {
		_ = r.Create(ctx, "ws-a", op(itoa(i), "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED, i))
	}
	page1, next, _ := r.List(ctx, "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED, 2, "")
	if len(page1) != 2 || next == "" {
		t.Fatalf("page1 len=%d next=%q", len(page1), next)
	}
	page2, next2, _ := r.List(ctx, "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED, 2, next)
	if len(page2) != 2 || next2 == "" {
		t.Fatalf("page2 len=%d next=%q", len(page2), next2)
	}
	page3, next3, _ := r.List(ctx, "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED, 2, next2)
	if len(page3) != 1 || next3 != "" {
		t.Fatalf("page3 len=%d next=%q", len(page3), next3)
	}
}

func testClaimPreventsConcurrentExecutor(t *testing.T, r agentoprepo.Repository) {
	ctx := t.Context()
	pending := op("claim", "ws-a", agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING, 100)
	pending.UpdatedAt = timestamppb.New(time.Unix(100, 0))
	if err := r.Create(ctx, "ws-a", pending); err != nil {
		t.Fatalf("Create: %v", err)
	}

	claimedAt := time.Unix(200, 0)
	claimed, err := r.Claim(ctx, "ws-a", "claim", "lease-a", claimedAt, claimedAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if claimed.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING || claimed.GetAttemptCount() != 1 {
		t.Fatalf("unexpected claimed operation: %v", claimed)
	}
	if err := r.RenewLease(ctx, "ws-a", "claim", "lease-a", claimedAt.Add(2*time.Minute)); err != nil {
		t.Fatalf("RenewLease: %v", err)
	}
	if _, err := r.Claim(ctx, "ws-a", "claim", "lease-b", claimedAt.Add(90*time.Second), claimedAt.Add(150*time.Second)); err != agentoprepo.ErrInProgress {
		t.Fatalf("concurrent Claim: want ErrInProgress, got %v", err)
	}
	claimed, err = r.Claim(ctx, "ws-a", "claim", "lease-b", claimedAt.Add(121*time.Second), claimedAt.Add(181*time.Second))
	if err != nil {
		t.Fatalf("Claim after lease expiry: %v", err)
	}

	claimed.Status = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED
	if err := r.SaveClaimed(ctx, "ws-a", "lease-a", claimed); err != agentoprepo.ErrLeaseLost {
		t.Fatalf("stale SaveClaimed: want ErrLeaseLost, got %v", err)
	}
	if err := r.SaveClaimed(ctx, "ws-a", "lease-b", claimed); err != nil {
		t.Fatalf("SaveClaimed: %v", err)
	}
}

func ids(ops []*agentsv1.AgentOperation) []string {
	out := make([]string, len(ops))
	for i, o := range ops {
		out[i] = o.GetId()
	}
	return out
}

const (
	pending   = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING
	running   = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING
	succeeded = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED
	failed    = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED
)

func create(t *testing.T, r agentoprepo.Repository, o *agentsv1.AgentOperation) {
	t.Helper()
	if err := r.Create(t.Context(), o.GetWorkspaceId(), o); err != nil {
		t.Fatalf("Create %s: %v", o.GetId(), err)
	}
}

func testEveryFieldRoundTrips(t *testing.T, r agentoprepo.Repository) {
	now := time.Unix(1000, 123456789)
	in := op("1", "ws", failed, 100)
	in.Error, in.AttemptCount, in.UpdatedAt = "失败 \x00", 3, timestamppb.New(now)
	create(t, r, in)
	if got, err := r.Get(t.Context(), "ws", "1"); err != nil || !proto.Equal(got, in) {
		t.Errorf("Get = %v, %v, want %v", got, err, in)
	}
	claimed, err := r.Claim(t.Context(), "ws", "1", "lease", now, now.Add(time.Minute))
	want := proto.Clone(in).(*agentsv1.AgentOperation)
	want.Status, want.Error, want.AttemptCount = running, "", 4
	if err != nil || !proto.Equal(claimed, want) {
		t.Errorf("Claim = %v, %v, want %v", claimed, err, want)
	}
	if got, err := r.Get(t.Context(), "ws", "1"); err != nil || !proto.Equal(got, want) {
		t.Errorf("Get after Claim = %v, %v, want %v", got, err, want)
	}
	want.Status, want.UpdatedAt = succeeded, timestamppb.New(now.Add(time.Second))
	if err := r.SaveClaimed(t.Context(), "ws", "lease", want); err != nil {
		t.Fatalf("SaveClaimed: %v", err)
	}
	if got, err := r.Get(t.Context(), "ws", "1"); err != nil || !proto.Equal(got, want) {
		t.Errorf("Get after SaveClaimed = %v, %v, want %v", got, err, want)
	}
	if done, _, err := r.List(t.Context(), "ws", succeeded, 0, ""); err != nil || len(done) != 1 {
		t.Errorf("List by the saved status = %v, %v", done, err)
	}
}

func testCreateIsExclusive(t *testing.T, r agentoprepo.Repository) {
	if err := r.Create(t.Context(), "ws-2", op("1", "ws", pending, 100)); err == nil {
		t.Error("an operation was created in another workspace than its own")
	}
	const writers = 6
	results := make([]error, writers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() { results[i] = r.Create(t.Context(), "ws", op("1", "ws", pending, int64(i))) })
	}
	wg.Wait()
	created := 0
	for _, err := range results {
		if err == nil {
			created++
		} else if !errors.Is(err, agentoprepo.ErrAlreadyExists) {
			t.Errorf("Create: %v, want ErrAlreadyExists", err)
		}
	}
	if created != 1 {
		t.Errorf("%d of %d identical operations were created", created, writers)
	}
}

func testOneOfManyClaimsWins(t *testing.T, r agentoprepo.Repository) {
	now := time.Unix(1000, 0)
	for round := range 8 {
		id := fmt.Sprint(round)
		create(t, r, op(id, "ws", pending, 100))
		results := make([]error, 8)
		var wg sync.WaitGroup
		for i := range results {
			wg.Go(func() { _, results[i] = r.Claim(t.Context(), "ws", id, fmt.Sprint(i), now, now.Add(time.Minute)) })
		}
		wg.Wait()
		winner := -1
		for i, err := range results {
			if err == nil {
				if winner >= 0 {
					t.Fatalf("round %d: claims %d and %d both succeeded", round, winner, i)
				}
				winner = i
			} else if !errors.Is(err, agentoprepo.ErrInProgress) {
				t.Errorf("Claim: %v, want ErrInProgress", err)
			}
		}
		if err := r.RenewLease(t.Context(), "ws", id, fmt.Sprint(winner), now.Add(time.Hour)); err != nil {
			t.Errorf("round %d: the winner %d does not hold the lease: %v", round, winner, err)
		}
		if got, err := r.Get(t.Context(), "ws", id); err != nil || got.GetAttemptCount() != 1 {
			t.Errorf("Get = %v, %v, want one attempt", got, err)
		}
	}
}

func testOnlyTheHolderSaves(t *testing.T, r agentoprepo.Repository) {
	now := time.Unix(1000, 0)
	create(t, r, op("1", "ws", pending, 100))
	change := op("1", "ws", succeeded, 100)
	lost := func(when string, ws, id, token string) {
		t.Helper()
		o := proto.Clone(change).(*agentsv1.AgentOperation)
		o.Id, o.WorkspaceId = id, ws
		if err := r.SaveClaimed(t.Context(), ws, token, o); !errors.Is(err, agentoprepo.ErrLeaseLost) {
			t.Errorf("%s: SaveClaimed: %v, want ErrLeaseLost", when, err)
		}
		if err := r.RenewLease(t.Context(), ws, id, token, now.Add(time.Hour)); !errors.Is(err, agentoprepo.ErrLeaseLost) {
			t.Errorf("%s: RenewLease: %v, want ErrLeaseLost", when, err)
		}
	}
	lost("without a claim", "ws", "1", "")
	if _, err := r.Claim(t.Context(), "ws", "1", "lease", now, now.Add(time.Minute)); err != nil {
		t.Fatalf("Claim: %v", err)
	}
	lost("with another token", "ws", "1", "other")
	lost("with no token", "ws", "1", "")
	lost("in another workspace", "ws-2", "1", "lease")
	lost("for a missing operation", "ws", "2", "lease")
	if err := r.SaveClaimed(t.Context(), "ws-2", "lease", change); err == nil {
		t.Error("an operation was saved in another workspace than its own")
	}
	if got, err := r.Get(t.Context(), "ws", "1"); err != nil || got.GetStatus() != running {
		t.Errorf("Get = %v, %v, want it running", got, err)
	}
}

func testClaimingByState(t *testing.T, r agentoprepo.Repository) {
	now := time.Unix(1000, 0)
	recent, old := op("recent", "ws", running, 100), op("old", "ws", running, 100)
	recent.UpdatedAt, old.UpdatedAt = timestamppb.New(now.Add(-30*time.Second)), timestamppb.New(now.Add(-2*time.Minute))
	for _, o := range []*agentsv1.AgentOperation{recent, old, op("pending", "ws", pending, 100), op("failed", "ws", failed, 100), op("done", "ws", succeeded, 100)} {
		create(t, r, o)
	}
	for id, want := range map[string]error{
		"pending": nil,
		"failed":  nil,
		"done":    agentoprepo.ErrCompleted,
		// Running without a lease counts as leased since its last change.
		"recent": agentoprepo.ErrInProgress,
		"old":    nil,
	} {
		got, err := r.Claim(t.Context(), "ws", id, "lease", now, now.Add(time.Minute))
		if !errors.Is(err, want) || got.GetId() != id {
			t.Errorf("Claim %s = %v, %v, want %v", id, got, err, want)
		}
	}
	if _, err := r.Claim(t.Context(), "ws", "none", "lease", now, now.Add(time.Minute)); !errors.Is(err, agentoprepo.ErrNotFound) {
		t.Errorf("Claim of a missing operation: %v, want ErrNotFound", err)
	}
	if _, err := r.Claim(t.Context(), "ws-2", "pending", "lease", now, now.Add(time.Minute)); !errors.Is(err, agentoprepo.ErrNotFound) {
		t.Errorf("Claim from another workspace: %v, want ErrNotFound", err)
	}
}

func testTiesAreOrderedByID(t *testing.T, r agentoprepo.Repository) {
	for _, id := range []string{"a", "c", "B", "b"} {
		create(t, r, op(id, "ws", pending, 100))
	}
	var got []string
	token := ""
	for {
		page, next, err := r.List(t.Context(), "ws", pending, 1, token)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		got = append(got, ids(page)...)
		if token = next; token == "" {
			break
		}
	}
	if !slices.Equal(got, []string{"c", "b", "a", "B"}) {
		t.Errorf("List = %q", got)
	}
}

func testDeleteForAgent(t *testing.T, r agentoprepo.Repository) {
	const failed = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED
	again := op("3", "ws-a", failed, 3)
	again.AgentId = "agent-1"
	for _, o := range []*agentsv1.AgentOperation{op("1", "ws-a", failed, 1), op("2", "ws-a", failed, 2), again, op("1", "ws-b", failed, 1)} {
		create(t, r, o)
	}
	for range 2 { // the second time there is nothing left
		if err := r.DeleteForAgent(t.Context(), "ws-a", "agent-1"); err != nil {
			t.Fatal(err)
		}
	}
	for ws, want := range map[string][]string{"ws-a": {"2"}, "ws-b": {"1"}} {
		left, _, err := r.List(t.Context(), ws, 0, 0, "")
		if err != nil || !slices.Equal(ids(left), want) {
			t.Errorf("%s has %v, %v, want %v", ws, ids(left), err, want)
		}
	}
}
