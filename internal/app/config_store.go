package app

import (
	"context"
	"sync"

	"butterfly.orx.me/core/log"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/config"
	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	configpostgres "go.orx.me/apps/butter/internal/repo/config/postgres"
	cryptokeypostgres "go.orx.me/apps/butter/internal/repo/cryptokey/postgres"
	"go.orx.me/apps/butter/internal/repo/quota"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type configBackend interface {
	configrepo.AgentRepository
	configrepo.GlobalMCPServerRepository
	configrepo.MCPServerRepository
	configrepo.RemoteAgentRepository
	configrepo.DaemonRuntimeRepository
	configrepo.ChannelRepository
	configrepo.ModelProviderRepository
	configrepo.ModelGroupRepository
	configrepo.NotifyGroupRepository
}

// ConfigStore is a runtime-selectable config repository wrapper. All CRUD
// calls require a workspace id; the convenience snapshot helpers
// (SyncToConfig, ListAgents/Channels/... AcrossWorkspaces) flatten every
// workspace's configs for the runtime layers that still consume the global
// AppConfig view.
type ConfigStore struct {
	mu      sync.RWMutex
	backend configBackend
}

func NewConfigStore() *ConfigStore {
	return &ConfigStore{backend: configmemory.New()}
}

func (s *ConfigStore) ActiveBackendName() string {
	switch s.current().(type) {
	case *configmemory.Store:
		return config.BackendMemory
	case *configpostgres.Store:
		return config.BackendPostgres
	default:
		return "unknown"
	}
}

func (s *ConfigStore) InitFromConfig(ctx context.Context, cfg *config.AppConfig) error {
	backend, err := s.newBackend(ctx, cfg)
	if err != nil {
		return err
	}

	s.mu.Lock()
	s.backend = backend
	s.mu.Unlock()

	return s.SyncToConfig(ctx, cfg)
}

func (s *ConfigStore) newBackend(ctx context.Context, cfg *config.AppConfig) (configBackend, error) {
	name, err := cfg.Backend()
	if err != nil {
		return nil, err
	}
	if name == config.BackendMemory {
		return configmemory.New(), nil
	}
	client, _, err := openPostgres(ctx, cfg)
	if err != nil {
		return nil, err
	}
	store := configpostgres.New(client, secretbox.NewKeyring(cryptokeypostgres.New(client)))
	if err := store.SealCredentials(ctx); err != nil {
		// They work as they are, and the janitor tries again every minute.
		log.FromContext(ctx).Error("credentials of MCP servers could not be sealed", "err", err)
	}
	if err := store.RecordDeletions(ctx); err != nil {
		// Until the janitor does it, agents that are deleted count as if they were not.
		log.FromContext(ctx).Error("the deletions of agents could not be recorded", "err", err)
	}
	return store, nil
}

// loadIntoConfig flattens the persisted configs from all workspaces into
// the legacy AppConfig view. Runtime services (runner, channel manager,
// cron) build their internal indexes from this snapshot and resolve
// workspace ownership via each entity's WorkspaceId field.
func (s *ConfigStore) loadIntoConfig(ctx context.Context, cfg *config.AppConfig) error {
	cfg.Agents = nil
	cfg.MCPServerConfigs = nil
	cfg.RemoteAgents = nil
	cfg.Channels = nil
	cfg.ModelProviders = nil
	cfg.ModelGroups = nil

	agents, err := s.current().ListAgentsAcrossWorkspaces(ctx)
	if err != nil {
		return err
	}

	migrationRequired := make(map[string]bool)
	for _, agent := range agents {
		if agent.GetLifecycleStatus() == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_MIGRATION_REQUIRED {
			if id := agent.GetAgentId(); id != "" {
				migrationRequired[scopedKey(agent.GetWorkspaceId(), id)] = true
			}
		}
	}

	for _, agent := range agents {
		if agent.GetLifecycleStatus() == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_MIGRATION_REQUIRED {
			continue
		}
		if hasTransitiveMigrationRequired(agent, migrationRequired, agents) {
			continue
		}
		cfg.Agents = append(cfg.Agents, agentsv1.Agent{})
		proto.Merge(&cfg.Agents[len(cfg.Agents)-1], agent)
	}

	mcpServers, err := s.current().ListMCPServersAcrossWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, server := range mcpServers {
		cfg.MCPServerConfigs = append(cfg.MCPServerConfigs, agentsv1.MCPServer{})
		proto.Merge(&cfg.MCPServerConfigs[len(cfg.MCPServerConfigs)-1], server)
	}

	remoteAgents, err := s.current().ListRemoteAgentsAcrossWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, agent := range remoteAgents {
		cfg.RemoteAgents = append(cfg.RemoteAgents, agentsv1.RemoteAgent{})
		proto.Merge(&cfg.RemoteAgents[len(cfg.RemoteAgents)-1], agent)
	}

	channels, err := s.current().ListChannelsAcrossWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, channel := range channels {
		cfg.Channels = append(cfg.Channels, agentsv1.AgentChannel{})
		proto.Merge(&cfg.Channels[len(cfg.Channels)-1], channel)
	}

	modelProviders, err := s.current().ListModelProvidersAcrossWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, provider := range modelProviders {
		cfg.ModelProviders = append(cfg.ModelProviders, agentsv1.ModelProvider{})
		proto.Merge(&cfg.ModelProviders[len(cfg.ModelProviders)-1], provider)
	}

	modelGroups, err := s.current().ListModelGroupsAcrossWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, group := range modelGroups {
		cfg.ModelGroups = append(cfg.ModelGroups, agentsv1.ModelGroup{})
		proto.Merge(&cfg.ModelGroups[len(cfg.ModelGroups)-1], group)
	}

	return nil
}

func scopedKey(workspaceID, agentID string) string {
	return workspaceID + "/" + agentID
}

// hasTransitiveMigrationRequired checks whether any child (via child_agent_ids)
// transitively depends on a MIGRATION_REQUIRED agent. Keys are scoped by
// workspace so duplicate agent_ids across workspaces don't interfere.
func hasTransitiveMigrationRequired(agent *agentsv1.Agent, blocked map[string]bool, allAgents []*agentsv1.Agent) bool {
	if len(agent.GetChildAgentIds()) == 0 {
		return false
	}
	wsID := agent.GetWorkspaceId()
	byID := make(map[string]*agentsv1.Agent, len(allAgents))
	for _, a := range allAgents {
		if a.GetWorkspaceId() != wsID {
			continue
		}
		if id := a.GetAgentId(); id != "" {
			byID[id] = a
		}
	}
	visited := make(map[string]bool)
	var walk func(id string) bool
	walk = func(id string) bool {
		if visited[id] {
			return false
		}
		visited[id] = true
		if blocked[scopedKey(wsID, id)] {
			return true
		}
		if child, ok := byID[id]; ok {
			for _, cid := range child.GetChildAgentIds() {
				if walk(cid) {
					return true
				}
			}
		}
		return false
	}
	for _, cid := range agent.GetChildAgentIds() {
		if walk(cid) {
			return true
		}
	}
	return false
}

// Connect has the memory backend keep to the limits, and delete the operations of
// the agents it purges. The other one has both in its database.
func (s *ConfigStore) Connect(limits quota.Source, operations agentoprepo.Repository) {
	store, ok := s.current().(*configmemory.Store)
	if !ok {
		return
	}
	store.SetLimits(limits)
	if operations, ok := operations.(configmemory.Operations); ok {
		store.SetOperations(operations)
	}
}

func (s *ConfigStore) RoomForAgent(ctx context.Context, workspaceID string) error {
	return s.current().RoomForAgent(ctx, workspaceID)
}

func (s *ConfigStore) SyncToConfig(ctx context.Context, cfg *config.AppConfig) error {
	return s.loadIntoConfig(ctx, cfg)
}

func (s *ConfigStore) current() configBackend {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.backend
}

// --- Agents ---

func (s *ConfigStore) ListAgents(ctx context.Context, workspaceID string) ([]*agentsv1.Agent, error) {
	return s.current().ListAgents(ctx, workspaceID)
}

func (s *ConfigStore) ListAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.Agent, error) {
	return s.current().ListAgentsAcrossWorkspaces(ctx)
}

func (s *ConfigStore) GetAgent(ctx context.Context, workspaceID, agentID string) (*agentsv1.Agent, error) {
	return s.current().GetAgent(ctx, workspaceID, agentID)
}

func (s *ConfigStore) CreateAgent(ctx context.Context, workspaceID string, agent *agentsv1.Agent) (*agentsv1.Agent, error) {
	return s.current().CreateAgent(ctx, workspaceID, agent)
}

func (s *ConfigStore) UpdateAgent(ctx context.Context, workspaceID string, agent *agentsv1.Agent) (*agentsv1.Agent, error) {
	return s.current().UpdateAgent(ctx, workspaceID, agent)
}

func (s *ConfigStore) UpdateAgentCAS(ctx context.Context, workspaceID string, agent *agentsv1.Agent, expectedVersion int64) (*agentsv1.Agent, error) {
	return s.current().UpdateAgentCAS(ctx, workspaceID, agent, expectedVersion)
}

func (s *ConfigStore) RestoreAgentCAS(ctx context.Context, workspaceID string, agent *agentsv1.Agent, expectedVersion int64) (*agentsv1.Agent, error) {
	return s.current().RestoreAgentCAS(ctx, workspaceID, agent, expectedVersion)
}

func (s *ConfigStore) CountAgents(ctx context.Context, workspaceID string) (map[string]int64, error) {
	return s.current().CountAgents(ctx, workspaceID)
}

func (s *ConfigStore) PurgeDeletedAgents(ctx context.Context, workspaceID string) ([]string, error) {
	return s.current().PurgeDeletedAgents(ctx, workspaceID)
}

func (s *ConfigStore) AgentIDPurged(ctx context.Context, workspaceID, agentID string) (bool, error) {
	return s.current().AgentIDPurged(ctx, workspaceID, agentID)
}

func (s *ConfigStore) DeleteAgent(ctx context.Context, workspaceID, agentID string) error {
	return s.current().DeleteAgent(ctx, workspaceID, agentID)
}

// --- MCP Servers ---

func (s *ConfigStore) ListMCPServers(ctx context.Context, workspaceID string) ([]*agentsv1.MCPServer, error) {
	return s.current().ListMCPServers(ctx, workspaceID)
}

func (s *ConfigStore) ListMCPServersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.MCPServer, error) {
	return s.current().ListMCPServersAcrossWorkspaces(ctx)
}

func (s *ConfigStore) GetMCPServer(ctx context.Context, workspaceID, id string) (*agentsv1.MCPServer, error) {
	return s.current().GetMCPServer(ctx, workspaceID, id)
}

func (s *ConfigStore) CreateMCPServer(ctx context.Context, workspaceID string, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	return s.current().CreateMCPServer(ctx, workspaceID, server)
}

func (s *ConfigStore) UpdateMCPServer(ctx context.Context, workspaceID string, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	return s.current().UpdateMCPServer(ctx, workspaceID, server)
}

func (s *ConfigStore) DeleteMCPServer(ctx context.Context, workspaceID, id string) error {
	return s.current().DeleteMCPServer(ctx, workspaceID, id)
}

// --- Global MCP Servers ---

func (s *ConfigStore) ListGlobalMCPServers(ctx context.Context) ([]*agentsv1.MCPServer, error) {
	return s.current().ListGlobalMCPServers(ctx)
}

func (s *ConfigStore) GetGlobalMCPServer(ctx context.Context, id string) (*agentsv1.MCPServer, error) {
	return s.current().GetGlobalMCPServer(ctx, id)
}

func (s *ConfigStore) CreateGlobalMCPServer(ctx context.Context, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	return s.current().CreateGlobalMCPServer(ctx, server)
}

func (s *ConfigStore) UpdateGlobalMCPServer(ctx context.Context, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	return s.current().UpdateGlobalMCPServer(ctx, server)
}

func (s *ConfigStore) DeleteGlobalMCPServer(ctx context.Context, id string) error {
	return s.current().DeleteGlobalMCPServer(ctx, id)
}

// --- Remote Agents ---

func (s *ConfigStore) ListRemoteAgents(ctx context.Context, workspaceID string) ([]*agentsv1.RemoteAgent, error) {
	return s.current().ListRemoteAgents(ctx, workspaceID)
}

func (s *ConfigStore) ListRemoteAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.RemoteAgent, error) {
	return s.current().ListRemoteAgentsAcrossWorkspaces(ctx)
}

func (s *ConfigStore) GetRemoteAgent(ctx context.Context, workspaceID, id string) (*agentsv1.RemoteAgent, error) {
	return s.current().GetRemoteAgent(ctx, workspaceID, id)
}

func (s *ConfigStore) CreateRemoteAgent(ctx context.Context, workspaceID string, agent *agentsv1.RemoteAgent) (*agentsv1.RemoteAgent, error) {
	return s.current().CreateRemoteAgent(ctx, workspaceID, agent)
}

func (s *ConfigStore) UpdateRemoteAgent(ctx context.Context, workspaceID string, agent *agentsv1.RemoteAgent) (*agentsv1.RemoteAgent, error) {
	return s.current().UpdateRemoteAgent(ctx, workspaceID, agent)
}

func (s *ConfigStore) DeleteRemoteAgent(ctx context.Context, workspaceID, id string) error {
	return s.current().DeleteRemoteAgent(ctx, workspaceID, id)
}

// --- Daemon Configs ---

func (s *ConfigStore) ListDaemonRuntimes(ctx context.Context, workspaceID string) ([]*agentsv1.DaemonRuntime, error) {
	return s.current().ListDaemonRuntimes(ctx, workspaceID)
}

func (s *ConfigStore) ListDaemonRuntimesAcrossWorkspaces(ctx context.Context) ([]*agentsv1.DaemonRuntime, error) {
	return s.current().ListDaemonRuntimesAcrossWorkspaces(ctx)
}

func (s *ConfigStore) GetDaemonRuntime(ctx context.Context, workspaceID, id string) (*agentsv1.DaemonRuntime, error) {
	return s.current().GetDaemonRuntime(ctx, workspaceID, id)
}

func (s *ConfigStore) CreateDaemonRuntime(ctx context.Context, workspaceID string, daemon *agentsv1.DaemonRuntime) (*agentsv1.DaemonRuntime, error) {
	return s.current().CreateDaemonRuntime(ctx, workspaceID, daemon)
}

func (s *ConfigStore) UpdateDaemonRuntime(ctx context.Context, workspaceID string, daemon *agentsv1.DaemonRuntime) (*agentsv1.DaemonRuntime, error) {
	return s.current().UpdateDaemonRuntime(ctx, workspaceID, daemon)
}

func (s *ConfigStore) DeleteDaemonRuntime(ctx context.Context, workspaceID, id string) error {
	return s.current().DeleteDaemonRuntime(ctx, workspaceID, id)
}

// --- Channels ---

func (s *ConfigStore) ListChannels(ctx context.Context, workspaceID string) ([]*agentsv1.AgentChannel, error) {
	return s.current().ListChannels(ctx, workspaceID)
}

func (s *ConfigStore) ListChannelsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.AgentChannel, error) {
	return s.current().ListChannelsAcrossWorkspaces(ctx)
}

func (s *ConfigStore) GetChannel(ctx context.Context, workspaceID, name string) (*agentsv1.AgentChannel, error) {
	return s.current().GetChannel(ctx, workspaceID, name)
}

func (s *ConfigStore) CreateChannel(ctx context.Context, workspaceID string, channel *agentsv1.AgentChannel) (*agentsv1.AgentChannel, error) {
	return s.current().CreateChannel(ctx, workspaceID, channel)
}

func (s *ConfigStore) UpdateChannel(ctx context.Context, workspaceID string, channel *agentsv1.AgentChannel) (*agentsv1.AgentChannel, error) {
	return s.current().UpdateChannel(ctx, workspaceID, channel)
}

func (s *ConfigStore) DeleteChannel(ctx context.Context, workspaceID, name string) error {
	return s.current().DeleteChannel(ctx, workspaceID, name)
}

// --- Model Providers ---

func (s *ConfigStore) ListModelProviders(ctx context.Context, workspaceID string) ([]*agentsv1.ModelProvider, error) {
	return s.current().ListModelProviders(ctx, workspaceID)
}

func (s *ConfigStore) ListModelProvidersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.ModelProvider, error) {
	return s.current().ListModelProvidersAcrossWorkspaces(ctx)
}

func (s *ConfigStore) GetModelProvider(ctx context.Context, workspaceID, name string) (*agentsv1.ModelProvider, error) {
	return s.current().GetModelProvider(ctx, workspaceID, name)
}

func (s *ConfigStore) CreateModelProvider(ctx context.Context, workspaceID string, provider *agentsv1.ModelProvider) (*agentsv1.ModelProvider, error) {
	return s.current().CreateModelProvider(ctx, workspaceID, provider)
}

func (s *ConfigStore) UpdateModelProvider(ctx context.Context, workspaceID string, provider *agentsv1.ModelProvider) (*agentsv1.ModelProvider, error) {
	return s.current().UpdateModelProvider(ctx, workspaceID, provider)
}

func (s *ConfigStore) DeleteModelProvider(ctx context.Context, workspaceID, name string) error {
	return s.current().DeleteModelProvider(ctx, workspaceID, name)
}

// --- Model Groups ---

func (s *ConfigStore) ListModelGroups(ctx context.Context, workspaceID string) ([]*agentsv1.ModelGroup, error) {
	return s.current().ListModelGroups(ctx, workspaceID)
}

func (s *ConfigStore) ListModelGroupsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.ModelGroup, error) {
	return s.current().ListModelGroupsAcrossWorkspaces(ctx)
}

func (s *ConfigStore) GetModelGroup(ctx context.Context, workspaceID, groupID string) (*agentsv1.ModelGroup, error) {
	return s.current().GetModelGroup(ctx, workspaceID, groupID)
}

func (s *ConfigStore) CreateModelGroup(ctx context.Context, workspaceID string, group *agentsv1.ModelGroup) (*agentsv1.ModelGroup, error) {
	return s.current().CreateModelGroup(ctx, workspaceID, group)
}

func (s *ConfigStore) UpdateModelGroup(ctx context.Context, workspaceID string, group *agentsv1.ModelGroup) (*agentsv1.ModelGroup, error) {
	return s.current().UpdateModelGroup(ctx, workspaceID, group)
}

func (s *ConfigStore) DeleteModelGroup(ctx context.Context, workspaceID, groupID string) error {
	return s.current().DeleteModelGroup(ctx, workspaceID, groupID)
}

// --- Notify Groups ---

func (s *ConfigStore) ListNotifyGroups(ctx context.Context, workspaceID string) ([]*agentsv1.NotifyGroup, error) {
	return s.current().ListNotifyGroups(ctx, workspaceID)
}

func (s *ConfigStore) ListNotifyGroupsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.NotifyGroup, error) {
	return s.current().ListNotifyGroupsAcrossWorkspaces(ctx)
}

func (s *ConfigStore) GetNotifyGroup(ctx context.Context, workspaceID, name string) (*agentsv1.NotifyGroup, error) {
	return s.current().GetNotifyGroup(ctx, workspaceID, name)
}

func (s *ConfigStore) CreateNotifyGroup(ctx context.Context, workspaceID string, group *agentsv1.NotifyGroup) (*agentsv1.NotifyGroup, error) {
	return s.current().CreateNotifyGroup(ctx, workspaceID, group)
}

func (s *ConfigStore) UpdateNotifyGroup(ctx context.Context, workspaceID string, group *agentsv1.NotifyGroup) (*agentsv1.NotifyGroup, error) {
	return s.current().UpdateNotifyGroup(ctx, workspaceID, group)
}

func (s *ConfigStore) DeleteNotifyGroup(ctx context.Context, workspaceID, name string) error {
	return s.current().DeleteNotifyGroup(ctx, workspaceID, name)
}
