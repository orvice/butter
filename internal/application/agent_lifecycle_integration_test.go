package application

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	agentopmemory "go.orx.me/apps/butter/internal/repo/agentop/memory"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	workspacememory "go.orx.me/apps/butter/internal/repo/workspace/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// newLifecycleAgentService returns a service with a store for operations, and the
// workspace ws-a with an owner and a member.
func newLifecycleAgentService(t *testing.T) (*AgentServiceServer, *configmemory.Store, *fakeConfigRuntime) {
	t.Helper()
	workspaces := workspacememory.New()
	if _, err := workspaces.CreateWorkspace(t.Context(), &agentsv1.Workspace{Id: "ws-a", Name: "Alpha", Slug: "ws-a"}); err != nil {
		t.Fatal(err)
	}
	for user, role := range map[string]string{"owner-user": "owner", "member-user": "member"} {
		if _, err := workspaces.AddMember(t.Context(), &agentsv1.WorkspaceMember{WorkspaceId: "ws-a", UserId: user, Role: role}); err != nil {
			t.Fatal(err)
		}
	}
	agents, rt := configmemory.New(), &fakeConfigRuntime{}
	svc := NewAgentServiceServer(agents)
	svc.SetWorkspaceRepo(workspaces)
	svc.SetRuntime(rt)
	svc.SetOperationRepo(agentopmemory.New())
	return svc, agents, rt
}

func createLifecycleAgent(t *testing.T, svc *AgentServiceServer, id string) {
	t.Helper()
	if _, err := svc.CreateAgent(ownerCtx(), connect.NewRequest(&agentsv1.CreateAgentRequest{Agent: llmAgent(id)})); err != nil {
		t.Fatalf("create: %v", err)
	}
}

func TestLifecycleTombstoneThenRestore(t *testing.T) {
	svc, _, _ := newLifecycleAgentService(t)
	ctx := ownerCtx()
	createLifecycleAgent(t, svc, "rt-agent")

	// Delete → tombstone.
	deleted, err := svc.DeleteAgent(ctx, connect.NewRequest(&agentsv1.DeleteAgentRequest{
		AgentId: "rt-agent", OperationId: "delete-op",
	}))
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted.Msg.GetOperation().GetId() != "delete-op" {
		t.Fatalf("delete operation = %q, want delete-op", deleted.Msg.GetOperation().GetId())
	}
	got, _ := svc.GetAgent(ctx, connect.NewRequest(&agentsv1.GetAgentRequest{AgentId: "rt-agent"}))
	if got.Msg.GetAgent().GetLifecycleStatus() != agentDeleted {
		t.Fatalf("want DELETED, got %v", got.Msg.GetAgent().GetLifecycleStatus())
	}
	stored, err := svc.GetAgentOperation(ctx, connect.NewRequest(&agentsv1.GetAgentOperationRequest{OperationId: "delete-op"}))
	if err != nil || !proto.Equal(stored.Msg.GetOperation(), deleted.Msg.GetOperation()) {
		t.Fatalf("GetAgentOperation = %v, %v", stored, err)
	}

	// Re-create with the same ID is steered to restore.
	_, err = svc.CreateAgent(ctx, connect.NewRequest(&agentsv1.CreateAgentRequest{Agent: llmAgent("rt-agent")}))
	wantCode(t, err, connect.CodeFailedPrecondition)

	// Restore → ACTIVE, for owners and admins only.
	restore := &agentsv1.RestoreAgentRequest{AgentId: "rt-agent", OperationId: "restore-op"}
	_, err = svc.RestoreAgent(memberCtx(), connect.NewRequest(restore))
	wantCode(t, err, connect.CodePermissionDenied)
	resp, err := svc.RestoreAgent(ctx, connect.NewRequest(restore))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if resp.Msg.GetAgent().GetLifecycleStatus() != agentActive || resp.Msg.GetAgent().GetDeletedAt() != nil {
		t.Fatalf("the restored agent is %v", resp.Msg.GetAgent())
	}

	// The same request again returns what the first one did.
	again, err := svc.RestoreAgent(ctx, connect.NewRequest(restore))
	if err != nil || !proto.Equal(again.Msg, resp.Msg) {
		t.Fatalf("the restoration again = %v, %v, want %v", again, err, resp.Msg)
	}
}

func TestLifecycleFailureIncludesOperationDetail(t *testing.T) {
	svc, _, rt := newLifecycleAgentService(t)
	createLifecycleAgent(t, svc, "detail-agent")
	rt.reloadErr = errors.New("out of reach")

	_, err := svc.DeleteAgent(ownerCtx(), connect.NewRequest(&agentsv1.DeleteAgentRequest{AgentId: "detail-agent"}))
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		t.Fatalf("want Connect error, got %v", err)
	}
	for _, detail := range connectErr.Details() {
		value, detailErr := detail.Value()
		if detailErr != nil {
			continue
		}
		if op, ok := value.(*agentsv1.AgentOperation); ok {
			if op.GetId() == "" || op.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED {
				t.Fatalf("unexpected operation detail: %v", op)
			}
			return
		}
	}
	t.Fatal("the failure did not include the AgentOperation")
}
