package app

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func enableThresholdContextGuard(h *modelGroupHarness, agentID string) {
	h.t.Helper()
	agent, err := h.store.GetAgent(h.ctx, mgTestWS, agentID)
	if err != nil {
		h.t.Fatal(err)
	}
	if agent.Config == nil {
		agent.Config = &agentsv1.AgentConfig{}
	}
	agent.Config.ContextGuard = &agentsv1.ContextGuardConfig{
		Strategy: agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_THRESHOLD,
	}
	if _, err := h.store.UpdateAgent(h.ctx, mgTestWS, agent); err != nil {
		h.t.Fatal(err)
	}
	if err := h.runtime.ReloadRunner(h.ctx); err != nil {
		h.t.Fatal(err)
	}
}

func lastEffectiveContextWindowLog(h *modelGroupHarness, agentID string) map[string]any {
	h.t.Helper()
	if h.logBuf == nil {
		h.t.Fatal("harness needs withTraceAndLogs() for effective context window assertions")
	}
	var last map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(h.logBuf.Bytes()), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			h.t.Fatalf("decode slog: %v", err)
		}
		if record["msg"] != "effective context window resolved" {
			continue
		}
		if record["agent"] != agentID {
			continue
		}
		last = record
	}
	return last
}

func assertEffectiveContextWindow(h *modelGroupHarness, agentID string, want float64, wantSource string) {
	h.t.Helper()
	record := lastEffectiveContextWindowLog(h, agentID)
	if record == nil {
		h.t.Fatalf("missing effective context window log for agent %q", agentID)
	}
	got, _ := record["effective_context_window"].(float64)
	if got != want {
		h.t.Fatalf("effective_context_window = %v, want %v (record %v)", got, want, record)
	}
	if wantSource != "" {
		src, _ := record["metadata_source"].(string)
		if src != wantSource {
			h.t.Fatalf("metadata_source = %q, want %q", src, wantSource)
		}
	}
}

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

func TestModelGroupIntegrationContextCapacityMixedKnownUnknown(t *testing.T) {
	h := newModelGroupHarness(t, withTraceAndLogs())
	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{
		{Name: "large", ContextWindowTokens: 128_000},
		{Name: "small", ContextWindowTokens: 128},
		{Name: "unknown-cap"},
	}, "")
	gid := h.createGroup("mix", []*agentsv1.ModelGroupMember{
		{Provider: "fake", Model: "large"},
		{Provider: "fake", Model: "unknown-cap"},
		{Provider: "fake", Model: "small"},
	}, 0)
	h.createLLMAgent("mix-guard", groupRef(gid), nil)
	enableThresholdContextGuard(h, "mix-guard")
	if _, err := h.run("mix-guard", "", "warm", false); err != nil {
		t.Fatal(err)
	}
	assertEffectiveContextWindow(h, "mix-guard", 128, "model")
}

func TestModelGroupIntegrationContextCapacityAllUnknownFallback(t *testing.T) {
	h := newModelGroupHarness(t, withTraceAndLogs())
	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{
		{Name: "unknown-effective-window-model-324"},
		{Name: "unknown-effective-window-model-325"},
	}, "")
	gid := h.createGroup("unknown", []*agentsv1.ModelGroupMember{
		{Provider: "fake", Model: "unknown-effective-window-model-324"},
		{Provider: "fake", Model: "unknown-effective-window-model-325"},
	}, 0)
	h.createLLMAgent("unknown-guard", groupRef(gid), nil)
	enableThresholdContextGuard(h, "unknown-guard")
	if _, err := h.run("unknown-guard", "", "warm", false); err != nil {
		t.Fatal(err)
	}
	assertEffectiveContextWindow(h, "unknown-guard", 128_000, "model")
}

func TestModelGroupIntegrationContextCapacityAgentOverridePrecedence(t *testing.T) {
	h := newModelGroupHarness(t, withTraceAndLogs())
	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{
		{Name: "large", ContextWindowTokens: 128_000},
		{Name: "small", ContextWindowTokens: 128},
	}, "")
	gid := h.createGroup("ov", []*agentsv1.ModelGroupMember{
		{Provider: "fake", Model: "large"},
		{Provider: "fake", Model: "small"},
	}, 0)
	h.createLLMAgent("ov-guard", groupRef(gid), nil)
	enableThresholdContextGuard(h, "ov-guard")
	if _, err := h.run("ov-guard", "", "warm", false); err != nil {
		t.Fatal(err)
	}
	assertEffectiveContextWindow(h, "ov-guard", 128, "model")

	agent, _ := h.store.GetAgent(h.ctx, mgTestWS, "ov-guard")
	agent.Config.ContextGuard.MaxTokens = 96_000
	if _, err := h.store.UpdateAgent(h.ctx, mgTestWS, agent); err != nil {
		t.Fatal(err)
	}
	if err := h.runtime.ReloadRunner(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.run("ov-guard", "", "after-override", false); err != nil {
		t.Fatal(err)
	}
	assertEffectiveContextWindow(h, "ov-guard", 96_000, "agent")
}

func TestModelGroupIntegrationContextCapacityReloadMembership(t *testing.T) {
	h := newModelGroupHarness(t, withTraceAndLogs())
	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{
		{Name: "large", ContextWindowTokens: 128_000},
		{Name: "small", ContextWindowTokens: 128},
	}, "")
	gid := h.createGroup("reload", []*agentsv1.ModelGroupMember{
		{Provider: "fake", Model: "large"},
	}, 0)
	h.createLLMAgent("reload-guard", groupRef(gid), nil)
	enableThresholdContextGuard(h, "reload-guard")
	if _, err := h.run("reload-guard", "", "warm-large", false); err != nil {
		t.Fatal(err)
	}
	assertEffectiveContextWindow(h, "reload-guard", 128_000, "model")

	h.updateGroup(&agentsv1.ModelGroup{
		GroupId: gid, Name: "reload",
		Members: []*agentsv1.ModelGroupMember{{Provider: "fake", Model: "small"}},
	})
	if err := h.runtime.ReloadRunner(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.run("reload-guard", "", "after-reload", false); err != nil {
		t.Fatal(err)
	}
	assertEffectiveContextWindow(h, "reload-guard", 128, "model")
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
