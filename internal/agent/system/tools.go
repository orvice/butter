package system

import (
	"fmt"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	configrepo "go.orx.me/apps/butter/internal/repo/config"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// --- Agent query tools ---

type listAgentsArgs struct{}

type agentInfo struct {
	AgentID     string `json:"agent_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
}

type listAgentsResult struct {
	Agents []agentInfo `json:"agents"`
}

func newListAgentsTool(agentRepo configrepo.AgentRepository) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "list_agents",
		Description: "List all registered agents across every workspace with their agent IDs, names, types, and descriptions.",
	}, func(tc agent.Context, _ listAgentsArgs) (listAgentsResult, error) {
		agents, err := agentRepo.ListAgentsAcrossWorkspaces(tc)
		if err != nil {
			return listAgentsResult{}, err
		}
		infos := make([]agentInfo, 0, len(agents))
		for _, a := range agents {
			infos = append(infos, agentInfo{
				AgentID:     a.GetAgentId(),
				Name:        a.GetName(),
				Description: a.GetDescription(),
				Type:        a.GetType().String(),
			})
		}
		return listAgentsResult{Agents: infos}, nil
	})
}

type getAgentArgs struct {
	AgentID     string `json:"agent_id" jsonschema:"the immutable agent_id of the agent to retrieve"`
	WorkspaceID string `json:"workspace_id,omitempty" jsonschema:"optional workspace id; if empty, scans every workspace and returns the first match"`
}

type getAgentResult struct {
	AgentID       string   `json:"agent_id"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Type          string   `json:"type"`
	Model         string   `json:"model,omitempty"`
	Instruction   string   `json:"instruction,omitempty"`
	ChildAgentIDs []string `json:"child_agent_ids,omitempty"`
}

func newGetAgentTool(agentRepo configrepo.AgentRepository) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "get_agent",
		Description: "Get detailed configuration of a specific agent by its immutable agent_id. Provide workspace_id to disambiguate; otherwise the first match across workspaces is returned.",
	}, func(tc agent.Context, args getAgentArgs) (getAgentResult, error) {
		var a *agentsv1.Agent
		if args.WorkspaceID != "" {
			found, err := agentRepo.GetAgent(tc, args.WorkspaceID, args.AgentID)
			if err != nil {
				return getAgentResult{}, fmt.Errorf("agent %q not found", args.AgentID)
			}
			a = found
		} else {
			all, listErr := agentRepo.ListAgentsAcrossWorkspaces(tc)
			if listErr != nil {
				return getAgentResult{}, listErr
			}
			for _, candidate := range all {
				if candidate.GetAgentId() == args.AgentID {
					a = candidate
					break
				}
			}
			if a == nil {
				return getAgentResult{}, fmt.Errorf("agent %q not found", args.AgentID)
			}
		}
		return getAgentResult{
			AgentID:       a.GetAgentId(),
			Name:          a.GetName(),
			Description:   a.GetDescription(),
			Type:          a.GetType().String(),
			Model:         a.GetConfig().GetModel(),
			Instruction:   a.GetConfig().GetInstruction(),
			ChildAgentIDs: a.GetChildAgentIds(),
		}, nil
	})
}
