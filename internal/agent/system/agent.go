package system

import (
	"context"
	"fmt"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/tool"

	internalagent "go.orx.me/apps/butter/internal/agent"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	// AgentName is the reserved name for the built-in system agent.
	AgentName = "system"

	systemInstruction = `You are the Butter system agent, a built-in administrative assistant.

Your capabilities:
- **Agent Management**: List all registered agents and view their detailed configurations.
- **Automation Management**: List, create, update, delete and run the automations of the current workspace, and inspect their runs and steps. A scheduled task is an automation with a schedule trigger that runs an agent.

When users ask about agents, use the list_agents or get_agent tools.
When users ask about scheduled tasks, cron jobs or automations, use the automation tools. Read an automation with get_automation before changing it and pass its version as expected_version.

Be concise and helpful. Format results clearly for the user.`
)

// NewAgent creates the built-in system agent with administrative tools.
// It requires an agent repository (for agent queries) and the automation service.
// model is the LLM model name to use; providers are used to resolve it.
func NewAgent(ctx context.Context, agentRepo configrepo.AgentRepository, automations AutomationService, model string, providers []agentsv1.ModelProvider) (agent.Agent, error) {
	tools, err := buildTools(agentRepo, automations)
	if err != nil {
		return nil, fmt.Errorf("building system agent tools: %w", err)
	}

	m, err := internalagent.ResolveModel(ctx, model, providers)
	if err != nil {
		return nil, fmt.Errorf("resolving model for system agent: %w", err)
	}

	return llmagent.New(llmagent.Config{
		Name:        AgentName,
		Description: "Built-in system agent for managing automations and querying agents.",
		Model:       m,
		Instruction: systemInstruction,
		Tools:       tools,
	})
}

// NewBuilderFunc returns an AgentBuilderFunc that can rebuild the system agent
// with a different model. This allows the system agent to inherit the model
// from the current chat's model selection.
func NewBuilderFunc(agentRepo configrepo.AgentRepository, automations AutomationService, providers []agentsv1.ModelProvider) func(ctx context.Context, model string) (agent.Agent, error) {
	return func(ctx context.Context, model string) (agent.Agent, error) {
		return NewAgent(ctx, agentRepo, automations, model, providers)
	}
}

func buildTools(agentRepo configrepo.AgentRepository, automations AutomationService) ([]tool.Tool, error) {
	builders := []func() (tool.Tool, error){
		func() (tool.Tool, error) { return newListAgentsTool(agentRepo) },
		func() (tool.Tool, error) { return newGetAgentTool(agentRepo) },
		func() (tool.Tool, error) { return newListAutomationsTool(automations) },
		func() (tool.Tool, error) { return newGetAutomationTool(automations) },
		func() (tool.Tool, error) { return newCreateAutomationTool(automations) },
		func() (tool.Tool, error) { return newUpdateAutomationTool(automations) },
		func() (tool.Tool, error) { return newDeleteAutomationTool(automations) },
		func() (tool.Tool, error) { return newRunAutomationTool(automations) },
		func() (tool.Tool, error) { return newListAutomationRunsTool(automations) },
		func() (tool.Tool, error) { return newGetAutomationRunTool(automations) },
	}

	tools := make([]tool.Tool, 0, len(builders))
	for _, build := range builders {
		t, err := build()
		if err != nil {
			return nil, err
		}
		tools = append(tools, t)
	}
	return tools, nil
}
