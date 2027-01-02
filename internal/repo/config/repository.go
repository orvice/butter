package configrepo

import (
	"context"
	"errors"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrAlreadyExists = errors.New("already exists")
	// ErrVersionConflict is returned by UpdateAgentCAS when the stored agent's
	// version no longer matches the caller's expected version.
	ErrVersionConflict = errors.New("agent version conflict")
	// ErrMissingAgentID is returned by Agent operations when the required
	// agent_id is empty. (workspace_id, agent_id) is the Agent repository's
	// logical primary key; every adapter rejects empty IDs at the seam.
	ErrMissingAgentID = errors.New("agent id required")
)

// AgentRepository defines CRUD operations for Agent configurations.
// All methods are scoped to a single workspace and address Agents by their
// immutable, workspace-unique agent_id — (workspace_id, agent_id) is the
// logical primary key. Agent.name remains an internal ADK runtime name whose
// per-workspace uniqueness the adapters preserve, but it never selects a
// record.
type AgentRepository interface {
	ListAgents(ctx context.Context, workspaceID string) ([]*agentsv1.Agent, error)

	// GetAgent returns the agent with the given workspace-scoped agent_id.
	GetAgent(ctx context.Context, workspaceID, agentID string) (*agentsv1.Agent, error)

	// CreateAgent inserts a new agent. The agent must carry a non-empty
	// agent_id; a duplicate agent_id or runtime name within the workspace
	// returns ErrAlreadyExists, and otherwise a workspace with as many agents
	// as it may have a *quota.ExceededError.
	CreateAgent(ctx context.Context, workspaceID string, agent *agentsv1.Agent) (*agentsv1.Agent, error)

	// UpdateAgent replaces the agent identified by agent.agent_id.
	UpdateAgent(ctx context.Context, workspaceID string, agent *agentsv1.Agent) (*agentsv1.Agent, error)

	// DeleteAgent removes the agent with the given workspace-scoped agent_id.
	DeleteAgent(ctx context.Context, workspaceID, agentID string) error

	// UpdateAgentCAS replaces the agent identified by agent.agent_id only
	// when the stored version equals expectedVersion, then bumps the stored
	// version by one. It returns ErrVersionConflict on a mismatch and
	// ErrNotFound when the agent is absent. The returned agent carries the
	// bumped version.
	UpdateAgentCAS(ctx context.Context, workspaceID string, agent *agentsv1.Agent, expectedVersion int64) (*agentsv1.Agent, error)

	// RestoreAgentCAS is UpdateAgentCAS for a deleted agent that comes back. It
	// counts again, so this also returns a *quota.ExceededError. Undoing a
	// deletion that failed is not limited and goes through UpdateAgentCAS.
	RestoreAgentCAS(ctx context.Context, workspaceID string, agent *agentsv1.Agent, expectedVersion int64) (*agentsv1.Agent, error)

	// ListAgentsAcrossWorkspaces returns agents from every workspace, used by
	// the runtime to (re)build runners across all configured tenants.
	ListAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.Agent, error)

	// RoomForAgent returns the error with which CreateAgent and RestoreAgentCAS
	// would refuse one more agent now. It is for before work that would have to be
	// undone; they check again.
	RoomForAgent(ctx context.Context, workspaceID string) error

	// CountAgents returns how many agents each workspace has, without the
	// deleted ones. An empty workspaceID counts those of every workspace.
	CountAgents(ctx context.Context, workspaceID string) (map[string]int64, error)

	// PurgeDeletedAgents deletes the agents of a workspace with the lifecycle
	// status DELETED for good, except for the DeletedAgentsKept that were deleted
	// last, and returns their IDs. Their operations go with them, all or nothing:
	// they hold the configuration, and retrying one would act on a new agent with
	// the same ID. Only the IDs are kept. If there are very many it deletes some,
	// and the next call goes on.
	PurgeDeletedAgents(ctx context.Context, workspaceID string) ([]string, error)

	// AgentIDPurged reports whether PurgeDeletedAgents ever deleted an agent
	// with this ID.
	AgentIDPurged(ctx context.Context, workspaceID, agentID string) (bool, error)
}

// DeletedAgentsKept is how many deleted agents a workspace can still restore.
const DeletedAgentsKept = 50

// IsDeleted reports whether the agent is a tombstone.
func IsDeleted(agent *agentsv1.Agent) bool {
	return agent.GetLifecycleStatus() == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED
}

// MCPServerRepository defines CRUD operations for MCPServer configurations.
type MCPServerRepository interface {
	ListMCPServers(ctx context.Context, workspaceID string) ([]*agentsv1.MCPServer, error)
	GetMCPServer(ctx context.Context, workspaceID, id string) (*agentsv1.MCPServer, error)
	CreateMCPServer(ctx context.Context, workspaceID string, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error)
	UpdateMCPServer(ctx context.Context, workspaceID string, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error)
	DeleteMCPServer(ctx context.Context, workspaceID, id string) error
	ListMCPServersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.MCPServer, error)
}

// GlobalMCPServerRepository defines CRUD operations for admin-managed MCP
// server presets that can be installed into workspaces.
type GlobalMCPServerRepository interface {
	ListGlobalMCPServers(ctx context.Context) ([]*agentsv1.MCPServer, error)
	GetGlobalMCPServer(ctx context.Context, id string) (*agentsv1.MCPServer, error)
	CreateGlobalMCPServer(ctx context.Context, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error)
	UpdateGlobalMCPServer(ctx context.Context, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error)
	DeleteGlobalMCPServer(ctx context.Context, id string) error
}

// RemoteAgentRepository defines CRUD operations for RemoteAgent configurations.
type RemoteAgentRepository interface {
	ListRemoteAgents(ctx context.Context, workspaceID string) ([]*agentsv1.RemoteAgent, error)
	GetRemoteAgent(ctx context.Context, workspaceID, id string) (*agentsv1.RemoteAgent, error)
	CreateRemoteAgent(ctx context.Context, workspaceID string, agent *agentsv1.RemoteAgent) (*agentsv1.RemoteAgent, error)
	UpdateRemoteAgent(ctx context.Context, workspaceID string, agent *agentsv1.RemoteAgent) (*agentsv1.RemoteAgent, error)
	DeleteRemoteAgent(ctx context.Context, workspaceID, id string) error
	ListRemoteAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.RemoteAgent, error)
}

// DaemonRuntimeRepository defines workspace-scoped daemon worker definitions.
type DaemonRuntimeRepository interface {
	ListDaemonRuntimes(ctx context.Context, workspaceID string) ([]*agentsv1.DaemonRuntime, error)
	GetDaemonRuntime(ctx context.Context, workspaceID, id string) (*agentsv1.DaemonRuntime, error)
	CreateDaemonRuntime(ctx context.Context, workspaceID string, daemon *agentsv1.DaemonRuntime) (*agentsv1.DaemonRuntime, error)
	UpdateDaemonRuntime(ctx context.Context, workspaceID string, daemon *agentsv1.DaemonRuntime) (*agentsv1.DaemonRuntime, error)
	DeleteDaemonRuntime(ctx context.Context, workspaceID, id string) error
	ListDaemonRuntimesAcrossWorkspaces(ctx context.Context) ([]*agentsv1.DaemonRuntime, error)
}

// ChannelRepository defines CRUD operations for AgentChannel configurations.
type ChannelRepository interface {
	ListChannels(ctx context.Context, workspaceID string) ([]*agentsv1.AgentChannel, error)
	GetChannel(ctx context.Context, workspaceID, name string) (*agentsv1.AgentChannel, error)
	CreateChannel(ctx context.Context, workspaceID string, channel *agentsv1.AgentChannel) (*agentsv1.AgentChannel, error)
	UpdateChannel(ctx context.Context, workspaceID string, channel *agentsv1.AgentChannel) (*agentsv1.AgentChannel, error)
	DeleteChannel(ctx context.Context, workspaceID, name string) error
	ListChannelsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.AgentChannel, error)
}

// ModelProviderRepository defines CRUD operations for LLM model provider configurations.
type ModelProviderRepository interface {
	ListModelProviders(ctx context.Context, workspaceID string) ([]*agentsv1.ModelProvider, error)
	GetModelProvider(ctx context.Context, workspaceID, name string) (*agentsv1.ModelProvider, error)
	CreateModelProvider(ctx context.Context, workspaceID string, provider *agentsv1.ModelProvider) (*agentsv1.ModelProvider, error)
	UpdateModelProvider(ctx context.Context, workspaceID string, provider *agentsv1.ModelProvider) (*agentsv1.ModelProvider, error)
	DeleteModelProvider(ctx context.Context, workspaceID, name string) error
	ListModelProvidersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.ModelProvider, error)
}

// ModelGroupRepository defines CRUD operations for workspace model failover groups.
type ModelGroupRepository interface {
	ListModelGroups(ctx context.Context, workspaceID string) ([]*agentsv1.ModelGroup, error)
	GetModelGroup(ctx context.Context, workspaceID, groupID string) (*agentsv1.ModelGroup, error)
	CreateModelGroup(ctx context.Context, workspaceID string, group *agentsv1.ModelGroup) (*agentsv1.ModelGroup, error)
	UpdateModelGroup(ctx context.Context, workspaceID string, group *agentsv1.ModelGroup) (*agentsv1.ModelGroup, error)
	DeleteModelGroup(ctx context.Context, workspaceID, groupID string) error
	ListModelGroupsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.ModelGroup, error)
}

// NotifyGroupRepository defines CRUD operations for outbound notification groups.
type NotifyGroupRepository interface {
	ListNotifyGroups(ctx context.Context, workspaceID string) ([]*agentsv1.NotifyGroup, error)
	GetNotifyGroup(ctx context.Context, workspaceID, name string) (*agentsv1.NotifyGroup, error)
	CreateNotifyGroup(ctx context.Context, workspaceID string, group *agentsv1.NotifyGroup) (*agentsv1.NotifyGroup, error)
	UpdateNotifyGroup(ctx context.Context, workspaceID string, group *agentsv1.NotifyGroup) (*agentsv1.NotifyGroup, error)
	DeleteNotifyGroup(ctx context.Context, workspaceID, name string) error
	ListNotifyGroupsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.NotifyGroup, error)
}
