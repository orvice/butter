package app

import (
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/modelgroup"
	telegrammemory "go.orx.me/apps/butter/internal/repo/telegram/memory"
	runtimeautomation "go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestModelGroupIntegrationHotReloadSnapshot(t *testing.T) {
	h, gid := setupABCGroupHarness(t)
	ref := groupRef(gid)
	h.createLLMAgent("hot", ref, nil)

	block := make(chan struct{})
	h.backend.ScriptCall("model-a", func(w http.ResponseWriter, r *http.Request, req openaifake.ChatCompletionRequest) {
		openaifake.WriteReply(w, req, "from-a")
		<-block
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = h.runner.Run(h.ctx, "hot", []*genai.Part{{Text: "inflight"}}, "", h.ctxInfo("hot-sess"), nil, nil)
	}()
	time.Sleep(50 * time.Millisecond)

	h.updateGroup(&agentsv1.ModelGroup{
		GroupId: gid, Name: "rot",
		Members: []*agentsv1.ModelGroupMember{{Provider: "fake", Model: "model-c"}},
	})
	h.backend.Answer("model-c", "only-c")
	close(block)
	<-done

	if _, err := h.run("hot", "", "after", false); err != nil {
		t.Fatal(err)
	}
	if h.backend.CallCount("model-c") < 1 {
		t.Fatal("post-reload generation should use new membership")
	}
}

func TestModelGroupIntegrationWorkspaceIsolation(t *testing.T) {
	h := newModelGroupHarness(t)
	backendB := openaifake.New(t)

	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{{Name: "shared"}}, "")
	gidA := h.createGroup("ga", []*agentsv1.ModelGroupMember{{Provider: "fake", Model: "shared"}}, 0)
	h.createLLMAgent("iso-a", groupRef(gidA), nil)

	ctxB := workspace.WithID(h.ctx, "ws-other")
	if _, err := h.store.CreateModelProvider(ctxB, "ws-other", &agentsv1.ModelProvider{
		Name: "fake-b", Type: "openai", BaseUrl: backendB.URL(), ApiKey: "k",
		Models: []*agentsv1.ModelConfig{{Name: "shared"}},
	}); err != nil {
		t.Fatal(err)
	}
	otherGroupSvc := application.NewModelGroupServiceServer(h.store, h.store)
	otherGroupSvc.SetRuntime(h.runtime)
	createdB, err := otherGroupSvc.CreateModelGroup(ctxB, connect.NewRequest(&agentsv1.CreateModelGroupRequest{
		ModelGroup: &agentsv1.ModelGroup{
			Name: "gb", Members: []*agentsv1.ModelGroupMember{{Provider: "fake-b", Model: "shared"}},
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.runtime.ReloadRunner(h.ctx); err != nil {
		t.Fatal(err)
	}
	gidB := createdB.Msg.GetModelGroup().GetGroupId()

	backendB.Answer("shared", "from-b")
	h.backend.Answer("shared", "from-a")
	if out, err := h.run("iso-a", "", "x", false); err != nil || out != "from-a" {
		t.Fatalf("ws-a = (%q, %v)", out, err)
	}

	if _, err := h.agentSvc.CreateAgent(ctxB, connect.NewRequest(&agentsv1.CreateAgentRequest{
		Agent: &agentsv1.Agent{
			Name: "iso-b", AgentId: "iso-b", WorkspaceId: "ws-other", Type: agentsv1.AgentType_AGENT_TYPE_LLM,
			Config: &agentsv1.AgentConfig{Model: modelgroup.Ref(gidB)},
		},
	})); err != nil {
		t.Fatal(err)
	}

	if _, err := h.agentSvc.CreateAgent(h.ctx, connect.NewRequest(&agentsv1.CreateAgentRequest{
		Agent: &agentsv1.Agent{
			Name: "bad", AgentId: "bad", Type: agentsv1.AgentType_AGENT_TYPE_LLM,
			Config: &agentsv1.AgentConfig{Model: modelgroup.Ref(gidB)},
		},
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("foreign group on ws-a should fail: %v", err)
	}
	_ = backendB.CallCount("shared")
}

func TestModelGroupIntegrationDeletionProtectionViaServices(t *testing.T) {
	h := newModelGroupHarness(t)
	autoRepo := runtimeautomation.NewMemoryDefinitionRepo()
	tgRepo := telegrammemory.New()
	guard := application.NewModelGroupReferenceGuard(h.store, h.store, autoRepo, tgRepo)
	h.groupSvc.SetReferenceGuard(guard)
	h.providerSvc.SetModelGroupGuard(guard)

	h.seedFakeProvider("openai", []*agentsv1.ModelConfig{{Name: "gpt-4o"}}, "http://unused.example")
	gid := h.createGroup("Primary", []*agentsv1.ModelGroupMember{{Provider: "openai", Model: "gpt-4o"}}, 0)
	ref := modelgroup.Ref(gid)

	if _, err := h.store.CreateAgent(h.ctx, mgTestWS, &agentsv1.Agent{
		Name: "ref", AgentId: "ref", Config: &agentsv1.AgentConfig{Model: ref},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.groupSvc.DeleteModelGroup(h.ctx, connect.NewRequest(&agentsv1.DeleteModelGroupRequest{GroupId: gid})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("delete group: %v", err)
	}
	if _, err := h.providerSvc.DeleteModelProvider(h.ctx, connect.NewRequest(&agentsv1.DeleteModelProviderRequest{Name: "openai"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("delete provider: %v", err)
	}

	renamed, err := h.groupSvc.GetModelGroup(h.ctx, connect.NewRequest(&agentsv1.GetModelGroupRequest{GroupId: gid}))
	if err != nil {
		t.Fatal(err)
	}
	renamed.Msg.GetModelGroup().Name = "Renamed"
	h.updateGroup(renamed.Msg.GetModelGroup())
	if _, err := h.groupSvc.DeleteModelGroup(h.ctx, connect.NewRequest(&agentsv1.DeleteModelGroupRequest{GroupId: gid})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("still referenced after rename: %v", err)
	}
}
