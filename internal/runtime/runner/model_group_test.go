package runner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/adk/v2/agent"
	adkrunner "google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/modelgroup"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func newGroupRunner(t *testing.T, backend *fakeBackend, modelRef, agentName string, modelNames []string, memberModels []string, groupID string) (*Service, []agentsv1.Agent) {
	t.Helper()
	models := make([]*agentsv1.ModelConfig, len(modelNames))
	for i, name := range modelNames {
		models[i] = &agentsv1.ModelConfig{Name: name}
		backend.answer(name, string(rune('A'+i))+"-reply")
	}
	members := make([]*agentsv1.ModelGroupMember, len(memberModels))
	for i, m := range memberModels {
		members[i] = &agentsv1.ModelGroupMember{Provider: "fake", Model: m}
	}
	agents := []agentsv1.Agent{{
		Name: agentName, AgentId: agentName, WorkspaceId: "ws-a",
		Config: &agentsv1.AgentConfig{Model: modelRef},
	}}
	providers := []agentsv1.ModelProvider{{
		Name: "fake", Type: "openai", BaseUrl: backend.URL(), WorkspaceId: "ws-a", Models: models,
	}}
	groups := []agentsv1.ModelGroup{{
		GroupId: groupID, WorkspaceId: "ws-a",
		Members: members,
	}}
	svc, err := NewService(context.Background(), agents, providers, groups,
		nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, agents
}

func TestModelGroupDefaultRotatesAcrossTurns(t *testing.T) {
	backend := newFakeBackend(t)
	svc, agents := newGroupRunner(t, backend, modelgroup.Ref("g-rot"), "rot-agent",
		[]string{"model-a", "model-b", "model-c"}, []string{"model-a", "model-b", "model-c"}, "g-rot")
	ci := turnCtxInfo(&agents[0])
	want := []string{"model-a", "model-b", "model-c", "model-a"}
	for i, modelID := range want {
		before := backend.callCount(modelID)
		if _, err := svc.Run(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "hi"}}, "", ci, nil, nil); err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
		if backend.callCount(modelID) != before+1 {
			t.Fatalf("turn %d: call count for %s = %d, want %d", i, modelID, backend.callCount(modelID), before+1)
		}
	}
}

func TestModelGroupOverrideRotatesAcrossTurns(t *testing.T) {
	backend := newFakeBackend(t)
	models := []*agentsv1.ModelConfig{{Name: "model-a"}, {Name: "model-b"}}
	for i, m := range models {
		backend.answer(m.GetName(), string(rune('A'+i))+"-reply")
	}
	group := []agentsv1.ModelGroup{{
		GroupId: "g-ov", WorkspaceId: "ws-a",
		Members: []*agentsv1.ModelGroupMember{
			{Provider: "fake", Model: "model-a"},
			{Provider: "fake", Model: "model-b"},
		},
	}}
	agents := []agentsv1.Agent{{
		Name: "ov-agent", AgentId: "ov-agent", WorkspaceId: "ws-a",
		Config: &agentsv1.AgentConfig{Model: "model-a"},
	}}
	providers := []agentsv1.ModelProvider{{Name: "fake", Type: "openai", BaseUrl: backend.URL(), WorkspaceId: "ws-a", Models: models}}
	svc, err := NewService(context.Background(), agents, providers, group,
		nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatal(err)
	}
	ci := turnCtxInfo(&agents[0])
	override := modelgroup.Ref("g-ov")
	for i, want := range []string{"model-a", "model-b", "model-a"} {
		before := backend.callCount(want)
		if _, err := svc.Run(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "hi"}}, override, ci, nil, nil); err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
		if got := backend.callCount(want); got != before+1 {
			t.Fatalf("turn %d: %s calls = %d, want %d", i, want, got, before+1)
		}
	}
}

func TestModelGroupTwoModelCallsInOneTurnAdvanceRotation(t *testing.T) {
	backend := newFakeBackend(t)
	models := []*agentsv1.ModelConfig{{Name: "model-a"}, {Name: "model-b"}}
	for i, m := range models {
		backend.answer(m.GetName(), string(rune('A'+i))+"-step")
	}
	groupRef := modelgroup.Ref("g-seq")
	agents := []agentsv1.Agent{{
		Name: "wf", AgentId: "wf", WorkspaceId: "ws-a", Type: agentsv1.AgentType_AGENT_TYPE_WORKFLOW,
		ChildAgentIds: []string{"step_a", "step_b"},
		Config: &agentsv1.AgentConfig{Workflow: &agentsv1.WorkflowConfig{
			Nodes: []*agentsv1.WorkflowNode{
				{Name: "step_a", Kind: agentsv1.WorkflowNodeKind_WORKFLOW_NODE_KIND_AGENT, AgentId: "step_a"},
				{Name: "step_b", Kind: agentsv1.WorkflowNodeKind_WORKFLOW_NODE_KIND_AGENT, AgentId: "step_b"},
			},
			Edges: []*agentsv1.WorkflowEdge{{From: "START", To: "step_a"}, {From: "step_a", To: "step_b"}},
		}},
	},
		{Name: "step_a", AgentId: "step_a", WorkspaceId: "ws-a", Config: &agentsv1.AgentConfig{Model: groupRef}},
		{Name: "step_b", AgentId: "step_b", WorkspaceId: "ws-a", Config: &agentsv1.AgentConfig{Model: groupRef}},
	}
	groups := []agentsv1.ModelGroup{{
		GroupId: "g-seq", WorkspaceId: "ws-a",
		Members: []*agentsv1.ModelGroupMember{
			{Provider: "fake", Model: "model-a"},
			{Provider: "fake", Model: "model-b"},
		},
	}}
	providers := []agentsv1.ModelProvider{{Name: "fake", Type: "openai", BaseUrl: backend.URL(), WorkspaceId: "ws-a", Models: models}}
	svc, err := NewService(context.Background(), agents, providers, groups,
		nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatal(err)
	}
	ci := turnCtxInfo(&agents[0])
	if _, err := svc.Run(context.Background(), "wf", []*genai.Part{{Text: "go"}}, "", ci, nil, nil); err != nil {
		t.Fatal(err)
	}
	if backend.callCount("model-a") != 1 || backend.callCount("model-b") != 1 {
		t.Fatalf("two LLM calls in one turn should rotate: a=%d b=%d", backend.callCount("model-a"), backend.callCount("model-b"))
	}
}

func TestModelGroupRegistryCursorSurvivesReloadAndPrunesDeletedGroup(t *testing.T) {
	backend := newFakeBackend(t)
	svc, agents := newGroupRunner(t, backend, modelgroup.Ref("g-keep"), "keep-agent",
		[]string{"model-a", "model-b", "model-c"}, []string{"model-a", "model-b", "model-c"}, "g-keep")
	groups := []agentsv1.ModelGroup{
		{GroupId: "g-keep", WorkspaceId: "ws-a", Members: []*agentsv1.ModelGroupMember{
			{Provider: "fake", Model: "model-a"},
			{Provider: "fake", Model: "model-b"},
			{Provider: "fake", Model: "model-c"},
		}},
		{GroupId: "g-drop", WorkspaceId: "ws-a", Members: []*agentsv1.ModelGroupMember{
			{Provider: "fake", Model: "model-a"},
		}},
	}
	providers := []agentsv1.ModelProvider{{
		Name: "fake", Type: "openai", BaseUrl: backend.URL(), WorkspaceId: "ws-a",
		Models: []*agentsv1.ModelConfig{{Name: "model-a"}, {Name: "model-b"}, {Name: "model-c"}},
	}}
	if err := svc.ReloadProtoAgents(context.Background(), agents, providers, groups, nil, nil); err != nil {
		t.Fatal(err)
	}
	ci := turnCtxInfo(&agents[0])
	for range 2 {
		if _, err := svc.Run(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "x"}}, "", ci, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	// Drop g-drop; g-keep cursor must continue (next turn starts at model-c).
	if err := svc.ReloadProtoAgents(context.Background(), agents, providers, groups[:1], nil, nil); err != nil {
		t.Fatal(err)
	}
	before := backend.callCount("model-c")
	if _, err := svc.Run(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "x"}}, "", ci, nil, nil); err != nil {
		t.Fatal(err)
	}
	if backend.callCount("model-c") != before+1 {
		t.Fatalf("cursor should survive reload; model-c calls = %d", backend.callCount("model-c"))
	}
}

func TestModelGroupReloadAppliesOnNextTurn(t *testing.T) {
	backend := newFakeBackend(t)
	svc, agents := newGroupRunner(t, backend, modelgroup.Ref("g-hot"), "hot-agent",
		[]string{"model-a", "model-b"}, []string{"model-a"}, "g-hot")
	ci := turnCtxInfo(&agents[0])
	if _, err := svc.Run(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "one"}}, "", ci, nil, nil); err != nil {
		t.Fatal(err)
	}
	models := []*agentsv1.ModelConfig{{Name: "model-a"}, {Name: "model-b"}}
	providers := []agentsv1.ModelProvider{{
		Name: "fake", Type: "openai", BaseUrl: backend.URL(), WorkspaceId: "ws-a", Models: models,
	}}
	updated := []agentsv1.ModelGroup{{
		GroupId: "g-hot", WorkspaceId: "ws-a",
		Members: []*agentsv1.ModelGroupMember{{Provider: "fake", Model: "model-b"}},
	}}
	if err := svc.ReloadProtoAgents(context.Background(), agents, providers, updated, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Run(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "two"}}, "", ci, nil, nil); err != nil {
		t.Fatal(err)
	}
	if backend.callCount("model-b") != 1 {
		t.Fatalf("after reload group should use new sole member model-b, calls=%d", backend.callCount("model-b"))
	}
}

func TestBuildOverriddenAgentRejectsGroupRefOnBuilderAgent(t *testing.T) {
	svc, err := NewService(context.Background(), nil, lifecycleProviders(), nil, nil, nil, nil,
		session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	var builderCalled bool
	svc.RegisterAgentWithBuilder("builtin", nil, func(context.Context, string) (agent.Agent, error) {
		builderCalled = true
		return nil, errors.New("builder should not run")
	})

	svc.mu.Lock()
	generation := svc.runtimeCache.generation
	svc.mu.Unlock()

	_, _, current, err := svc.buildOverriddenAgent(context.Background(), "builtin", modelgroup.Ref("g-1"), generation)
	if current == false {
		t.Fatal("expected current generation")
	}
	if err == nil || builderCalled {
		t.Fatalf("want group-ref error without invoking builder, err=%v called=%v", err, builderCalled)
	}
	if !strings.Contains(err.Error(), "group") {
		t.Fatalf("error = %v", err)
	}
}

func TestModelGroupRejectsForeignWorkspaceRef(t *testing.T) {
	backend := newFakeBackend(t)
	models := []*agentsv1.ModelConfig{{Name: "model-a"}}
	agents := []agentsv1.Agent{{
		Name: "ws-agent", AgentId: "ws-agent", WorkspaceId: "ws-a",
		Config: &agentsv1.AgentConfig{Model: modelgroup.Ref("g-ws-b")},
	}}
	groups := []agentsv1.ModelGroup{{
		GroupId: "g-ws-b", WorkspaceId: "ws-b",
		Members: []*agentsv1.ModelGroupMember{{Provider: "fake", Model: "model-a"}},
	}}
	providers := []agentsv1.ModelProvider{{
		Name: "fake", Type: "openai", BaseUrl: backend.URL(), WorkspaceId: "ws-a", Models: models,
	}}
	_, err := NewService(context.Background(), agents, providers, groups,
		nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("NewService err = %v, want foreign group not found", err)
	}
}

func TestModelGroupTwoWorkspacesSameModelsDoNotCross(t *testing.T) {
	backendA := newFakeBackend(t)
	backendB := newFakeBackend(t)
	models := []*agentsv1.ModelConfig{{Name: "shared-model"}}
	backendA.answer("shared-model", "from-ws-a")
	backendB.answer("shared-model", "from-ws-b")
	agents := []agentsv1.Agent{
		{Name: "agent-a", AgentId: "agent-a", WorkspaceId: "ws-a", Config: &agentsv1.AgentConfig{Model: modelgroup.Ref("g-a")}},
		{Name: "agent-b", AgentId: "agent-b", WorkspaceId: "ws-b", Config: &agentsv1.AgentConfig{Model: modelgroup.Ref("g-b")}},
	}
	groups := []agentsv1.ModelGroup{
		{GroupId: "g-a", WorkspaceId: "ws-a", Members: []*agentsv1.ModelGroupMember{{Provider: "fake-a", Model: "shared-model"}}},
		{GroupId: "g-b", WorkspaceId: "ws-b", Members: []*agentsv1.ModelGroupMember{{Provider: "fake-b", Model: "shared-model"}}},
	}
	providers := []agentsv1.ModelProvider{
		{Name: "fake-a", Type: "openai", BaseUrl: backendA.URL(), WorkspaceId: "ws-a", Models: models},
		{Name: "fake-b", Type: "openai", BaseUrl: backendB.URL(), WorkspaceId: "ws-b", Models: models},
	}
	svc, err := NewService(context.Background(), agents, providers, groups,
		nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatal(err)
	}
	outA, err := svc.Run(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "x"}}, "", turnCtxInfo(&agents[0]), nil, nil)
	if err != nil || outA != "from-ws-a" {
		t.Fatalf("ws-a = (%q, %v)", outA, err)
	}
	outB, err := svc.Run(context.Background(), agents[1].GetName(), []*genai.Part{{Text: "x"}}, "", turnCtxInfo(&agents[1]), nil, nil)
	if err != nil || outB != "from-ws-b" {
		t.Fatalf("ws-b = (%q, %v)", outB, err)
	}
}
