package runner

import (
	"testing"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Two workspaces use the same name and the same agent_id for different agents.
func TestAgentsAreFoundInTheirWorkspace(t *testing.T) {
	svc := NewServiceForTestAgents(
		&agentsv1.Agent{WorkspaceId: "ws-a", Name: "Assistant", AgentId: "assistant", DisplayName: "A's", Config: &agentsv1.AgentConfig{Model: "model-a"}},
		&agentsv1.Agent{WorkspaceId: "ws-b", Name: "Assistant", AgentId: "assistant", DisplayName: "B's", Type: agentsv1.AgentType_AGENT_TYPE_PI, Config: &agentsv1.AgentConfig{Model: "model-b"}},
		&agentsv1.Agent{WorkspaceId: "ws-b", Name: "Only", AgentId: "only", DisplayName: "Only B's", Config: &agentsv1.AgentConfig{Model: "model-only"}},
	)
	svc.agents[builtInKey("system")] = nil

	for _, tc := range []struct{ workspaceID, agentID, name, display, model string }{
		{"ws-a", "assistant", "Assistant", "A's", "model-a"},
		{"ws-b", "assistant", "Assistant", "B's", "model-b"},
		{"ws-a", "only", "", "", ""},
		{"ws-c", "assistant", "", "", ""},
		{"ws-a", "system", "", "", ""},
		// Without a workspace only what is unambiguous is found.
		{"", "only", "Only", "Only B's", "model-only"},
		{"", "assistant", "", "", ""},
		{"", "system", "system", "system", ""},
	} {
		name, ok := svc.ResolveAgentRef(tc.workspaceID, tc.agentID)
		if name != tc.name || ok != (tc.name != "") {
			t.Errorf("ResolveAgentRef(%q, %q) = %q, %v, want %q", tc.workspaceID, tc.agentID, name, ok, tc.name)
		}
		if !ok {
			continue
		}
		id, display, _ := svc.GetAgentIdentity(tc.workspaceID, name)
		if id != tc.agentID || display != tc.display {
			t.Errorf("GetAgentIdentity(%q, %q) = %q, %q", tc.workspaceID, name, id, display)
		}
		if model, _, _, _ := svc.GetAgentMeta(tc.workspaceID, name); model != tc.model {
			t.Errorf("GetAgentMeta(%q, %q) = %q, want %q", tc.workspaceID, name, model, tc.model)
		}
	}
	for workspaceID, want := range map[string]bool{"ws-a": true, "ws-b": false} {
		if got, ok := svc.SupportsModelOverride(workspaceID, "assistant"); !ok || got != want {
			t.Errorf("SupportsModelOverride(%q) = %v, %v, want %v", workspaceID, got, ok, want)
		}
	}
	for name, want := range map[string]bool{"Assistant": true, "system": true, "nobody": false} {
		if got := svc.HasAgent(name); got != want {
			t.Errorf("HasAgent(%q) = %v", name, got)
		}
	}
}
