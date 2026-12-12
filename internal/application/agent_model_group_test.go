package application

import (
	"testing"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/modelgroup"
	"go.orx.me/apps/butter/internal/repo/config/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestCreateAgentAcceptsWorkspaceGroupModel(t *testing.T) {
	store := memory.New()
	ref := seedModelCatalog(t, store)
	svc := NewAgentServiceServer(store)
	svc.SetModelGroupRepo(store)

	_, err := svc.CreateAgent(testCtx(), connect.NewRequest(&agentsv1.CreateAgentRequest{
		Agent: &agentsv1.Agent{
			Name: "g-agent", AgentId: "g-agent", Type: agentsv1.AgentType_AGENT_TYPE_LLM,
			Config: &agentsv1.AgentConfig{Model: ref},
		},
	}))
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
}

func TestCreateAgentRejectsUnknownGroupModel(t *testing.T) {
	store := memory.New()
	_ = seedModelCatalog(t, store)
	svc := NewAgentServiceServer(store)
	svc.SetModelGroupRepo(store)

	_, err := svc.CreateAgent(testCtx(), connect.NewRequest(&agentsv1.CreateAgentRequest{
		Agent: &agentsv1.Agent{
			Name: "bad", AgentId: "bad", Type: agentsv1.AgentType_AGENT_TYPE_LLM,
			Config: &agentsv1.AgentConfig{Model: modelgroup.Ref("missing")},
		},
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("err = %v, want InvalidArgument", err)
	}
}

func TestInvokeAgentValidatesGroupModelOverride(t *testing.T) {
	store := memory.New()
	ref := seedModelCatalog(t, store)
	fake := &invokeTestRunner{idToName: map[string]string{"helper-v2": "helper"}, response: "ok"}
	svc := NewAgentServiceServer(store)
	svc.SetModelGroupRepo(store)
	svc.runnerSvc = fake
	svc.SetSessionAuthorizer(allowAllTurns{})

	if _, err := svc.InvokeAgent(testCtx(), connect.NewRequest(&agentsv1.InvokeAgentRequest{
		AgentId: "helper-v2", Input: "hi", ModelOverride: ref,
	})); err != nil {
		t.Fatalf("valid group override: %v", err)
	}

	if _, err := svc.InvokeAgent(testCtx(), connect.NewRequest(&agentsv1.InvokeAgentRequest{
		AgentId: "helper-v2", Input: "hi", ModelOverride: modelgroup.Ref("nope"),
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unknown group err = %v, want InvalidArgument", err)
	}

	if _, err := svc.InvokeAgent(testCtx(), connect.NewRequest(&agentsv1.InvokeAgentRequest{
		AgentId: "helper-v2", Input: "hi", ModelOverride: "fast",
	})); err != nil {
		t.Fatalf("alias override should pass through: %v", err)
	}
}
