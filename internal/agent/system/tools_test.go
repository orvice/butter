package system

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/repo/config/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const wsTest = "ws-test"

func seedAgents(t *testing.T, store *memory.Store, agents ...*agentsv1.Agent) {
	t.Helper()
	ctx := context.Background()
	for _, a := range agents {
		if _, err := store.CreateAgent(ctx, wsTest, a); err != nil {
			t.Fatalf("seed agent %q: %v", a.GetName(), err)
		}
	}
}

func TestNewListAgentsTool(t *testing.T) {
	store := memory.New()
	seedAgents(t, store,
		&agentsv1.Agent{AgentId: "agent-a", Name: "agent-a", Description: "First agent", Type: agentsv1.AgentType_AGENT_TYPE_LLM},
		&agentsv1.Agent{AgentId: "agent-b", Name: "agent-b", Description: "Second agent", Type: agentsv1.AgentType_AGENT_TYPE_SEQUENTIAL},
	)

	tool, err := newListAgentsTool(store)
	if err != nil {
		t.Fatalf("newListAgentsTool: %v", err)
	}
	if tool.Name() != "list_agents" {
		t.Errorf("expected name list_agents, got %s", tool.Name())
	}
}

func TestNewGetAgentTool(t *testing.T) {
	store := memory.New()
	seedAgents(t, store,
		&agentsv1.Agent{AgentId: "test-agent", Name: "test-agent", Description: "A test agent"},
	)

	tool, err := newGetAgentTool(store)
	if err != nil {
		t.Fatalf("newGetAgentTool: %v", err)
	}
	if tool.Name() != "get_agent" {
		t.Errorf("expected name get_agent, got %s", tool.Name())
	}
}

func TestBuildTools(t *testing.T) {
	store := memory.New()

	tools, err := buildTools(store, nil)
	if err != nil {
		t.Fatalf("buildTools: %v", err)
	}
	expectedNames := map[string]bool{
		"list_agents":          true,
		"get_agent":            true,
		"list_automations":     true,
		"get_automation":       true,
		"create_automation":    true,
		"update_automation":    true,
		"delete_automation":    true,
		"run_automation":       true,
		"list_automation_runs": true,
		"get_automation_run":   true,
	}
	if len(tools) != len(expectedNames) {
		t.Errorf("expected %d tools, got %d", len(expectedNames), len(tools))
	}
	for _, tool := range tools {
		if !expectedNames[tool.Name()] {
			t.Errorf("unexpected tool name: %s", tool.Name())
		}
		delete(expectedNames, tool.Name())
	}
	for name := range expectedNames {
		t.Errorf("missing tool %s", name)
	}
}

func TestBuildToolsHasNoCronTools(t *testing.T) {
	tools, err := buildTools(memory.New(), nil)
	if err != nil {
		t.Fatalf("buildTools: %v", err)
	}
	for _, tool := range tools {
		if strings.Contains(tool.Name(), "cron") {
			t.Errorf("legacy cron tool still registered: %s", tool.Name())
		}
	}
}

func TestSummarizeAutomationOmitsWebhookDetails(t *testing.T) {
	a := &agentsv1.Automation{
		Name:    "daily",
		Version: "v1",
		Enabled: true,
		Trigger: &agentsv1.AutomationTrigger{
			Type:     agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
			Schedule: &agentsv1.AutomationScheduleTrigger{Schedule: "0 9 * * *", Timezone: "Asia/Shanghai"},
		},
		Steps: []*agentsv1.AutomationStep{
			{Name: "hook", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK,
				CallWebhook: &agentsv1.AutomationCallWebhookStep{Url: "https://example.test/secret", Headers: map[string]string{"Authorization": "secret"}}},
			{Name: "agent", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT,
				InvokeAgent: &agentsv1.AutomationInvokeAgentStep{AgentId: "agent-1", Input: "hello"}},
		},
	}
	info := summarizeAutomation(a)
	raw, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret") {
		t.Fatalf("summary leaks webhook details: %s", raw)
	}
	if info.Schedule != "0 9 * * *" || info.Timezone != "Asia/Shanghai" || info.Version != "v1" {
		t.Fatalf("unexpected summary: %+v", info)
	}
	if len(info.Steps) != 2 || info.Steps[1].AgentID != "agent-1" || info.Steps[1].Input != "hello" {
		t.Fatalf("unexpected steps: %+v", info.Steps)
	}
}
