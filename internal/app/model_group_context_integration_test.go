package app

import (
	"strings"
	"testing"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestModelGroupIntegrationContextGuardMinCapacity(t *testing.T) {
	const marker = "[System: The conversation was compacted because it exceeded the context window."
	h := newModelGroupHarness(t)
	models := []*agentsv1.ModelConfig{
		{Name: "large", ContextWindowTokens: 128_000},
		{Name: "small", ContextWindowTokens: 128},
	}
	h.seedFakeProvider("fake", models, "")
	gid := h.createGroup("cap", []*agentsv1.ModelGroupMember{
		{Provider: "fake", Model: "large"},
		{Provider: "fake", Model: "small"},
	}, 0)
	h.createLLMAgent("guard", groupRef(gid), nil)
	// Override context guard max on agent via update through store
	agent, err := h.store.GetAgent(h.ctx, mgTestWS, "guard")
	if err != nil {
		t.Fatal(err)
	}
	agent.Config.ContextGuard = &agentsv1.ContextGuardConfig{
		Strategy: agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_THRESHOLD,
	}
	if _, err := h.store.UpdateAgent(h.ctx, mgTestWS, agent); err != nil {
		t.Fatal(err)
	}
	if err := h.runtime.ReloadRunner(h.ctx); err != nil {
		t.Fatal(err)
	}

	long := strings.Repeat("group capacity min member. ", 30)
	if _, err := h.run("guard", "", long, false); err != nil {
		t.Fatal(err)
	}
	compacted := strings.Contains(h.backend.LastInput("large"), marker) || strings.Contains(h.backend.LastInput("small"), marker)
	if !compacted {
		t.Fatal("group guard should compact using min member capacity")
	}

	// Agent override still wins: raise max_tokens above min and avoid compaction on short follow-up.
	agent, _ = h.store.GetAgent(h.ctx, mgTestWS, "guard")
	agent.Config.ContextGuard.MaxTokens = 200_000
	if _, err := h.store.UpdateAgent(h.ctx, mgTestWS, agent); err != nil {
		t.Fatal(err)
	}
	if err := h.runtime.ReloadRunner(h.ctx); err != nil {
		t.Fatal(err)
	}
	before := h.backend.CallCount("large") + h.backend.CallCount("small")
	if _, err := h.run("guard", "", "short", false); err != nil {
		t.Fatal(err)
	}
	after := h.backend.CallCount("large") + h.backend.CallCount("small")
	if after != before+1 {
		t.Fatalf("override run should still call model")
	}
}

func TestModelGroupIntegrationSingleModelContextGuardRegression(t *testing.T) {
	const marker = "[System: The conversation was compacted because it exceeded the context window."
	h := newModelGroupHarness(t)
	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{{Name: "solo", ContextWindowTokens: 128}}, "")
	h.createLLMAgent("solo-agent", "solo", nil)
	agent, err := h.store.GetAgent(h.ctx, mgTestWS, "solo-agent")
	if err != nil {
		t.Fatal(err)
	}
	agent.Config.ContextGuard = &agentsv1.ContextGuardConfig{
		Strategy: agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_THRESHOLD,
	}
	if _, err := h.store.UpdateAgent(h.ctx, mgTestWS, agent); err != nil {
		t.Fatal(err)
	}
	if err := h.runtime.ReloadRunner(h.ctx); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("solo model guard path. ", 30)
	if _, err := h.run("solo-agent", "", long, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.backend.LastInput("solo"), marker) {
		t.Fatal("single-model path still compacts")
	}
}