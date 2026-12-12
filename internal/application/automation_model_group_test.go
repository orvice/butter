package application

import (
	"testing"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/modelgroup"
	"go.orx.me/apps/butter/internal/repo/config/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestAutomationRejectsUnknownGroupModelOverride(t *testing.T) {
	store := memory.New()
	_ = seedModelCatalog(t, store)
	svc, _, _, _, _ := newAutomationTestService()
	svc.SetModelGroupRepo(store)

	auto := validAutomation("daily")
	auto.Steps[0].GetInvokeAgent().ModelOverride = modelgroup.Ref("missing")
	_, err := svc.CreateAutomation(testCtx(), connect.NewRequest(&agentsv1.CreateAutomationRequest{Automation: auto}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("err = %v, want InvalidArgument", err)
	}
}

func TestAutomationAcceptsWorkspaceGroupModelOverride(t *testing.T) {
	store := memory.New()
	ref := seedModelCatalog(t, store)
	svc, _, _, _, _ := newAutomationTestService()
	svc.SetModelGroupRepo(store)

	auto := validAutomation("group-run")
	auto.Steps[0].GetInvokeAgent().ModelOverride = ref
	if _, err := svc.CreateAutomation(testCtx(), connect.NewRequest(&agentsv1.CreateAutomationRequest{Automation: auto})); err != nil {
		t.Fatalf("CreateAutomation: %v", err)
	}
}
