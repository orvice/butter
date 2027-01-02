// Package postgres implements the config repositories backed by PostgreSQL.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/ent"
	entagent "go.orx.me/apps/butter/internal/ent/agent"
	"go.orx.me/apps/butter/internal/ent/predicate"
	entpurged "go.orx.me/apps/butter/internal/ent/purgedagentid"
	"go.orx.me/apps/butter/internal/postgres"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements every config repository backed by PostgreSQL.
type Store struct {
	client *ent.Client

	globalMCP      resource[agentsv1.MCPServer, *agentsv1.MCPServer]
	mcpServers     resource[agentsv1.MCPServer, *agentsv1.MCPServer]
	remoteAgents   resource[agentsv1.RemoteAgent, *agentsv1.RemoteAgent]
	daemonRuntimes resource[agentsv1.DaemonRuntime, *agentsv1.DaemonRuntime]
	channels       resource[agentsv1.AgentChannel, *agentsv1.AgentChannel]
	modelProviders resource[agentsv1.ModelProvider, *agentsv1.ModelProvider]
	modelGroups    resource[agentsv1.ModelGroup, *agentsv1.ModelGroup]
	notifyGroups   resource[agentsv1.NotifyGroup, *agentsv1.NotifyGroup]
}

var (
	_ configrepo.AgentRepository           = (*Store)(nil)
	_ configrepo.GlobalMCPServerRepository = (*Store)(nil)
	_ configrepo.MCPServerRepository       = (*Store)(nil)
	_ configrepo.RemoteAgentRepository     = (*Store)(nil)
	_ configrepo.DaemonRuntimeRepository   = (*Store)(nil)
	_ configrepo.ChannelRepository         = (*Store)(nil)
	_ configrepo.ModelProviderRepository   = (*Store)(nil)
	_ configrepo.ModelGroupRepository      = (*Store)(nil)
	_ configrepo.NotifyGroupRepository     = (*Store)(nil)
)

// cutMCPServer takes out the URL, whose path and query can be a key as much as the
// headers can, the OAuth client secret, and the resource, which often is the URL.
func cutMCPServer(srv *agentsv1.MCPServer) *agentsv1.MCPServer {
	secret := &agentsv1.MCPServer{Url: srv.GetUrl(), Headers: srv.GetHeaders()}
	srv.Url, srv.Headers = "", nil
	if oauth := srv.GetAuth().GetOauth2(); oauth.GetClientSecret() != "" || oauth.GetResource() != "" {
		secret.Auth = &agentsv1.MCPServerAuth{Oauth2: &agentsv1.MCPServerOAuth2Config{ClientSecret: oauth.GetClientSecret(), Resource: oauth.GetResource()}}
		oauth.ClientSecret, oauth.Resource = "", ""
	}
	return secret
}

// New returns a store that seals the credentials of MCP servers with keyring.
func New(client *ent.Client, keyring *secretbox.Keyring) *Store {
	return &Store{
		client: client,
		globalMCP: resource[agentsv1.MCPServer, *agentsv1.MCPServer]{
			client: client, kind: "global_mcp_server", label: "global mcp server",
			key: (*agentsv1.MCPServer).GetId,
			own: func(m *agentsv1.MCPServer, ws string) { m.WorkspaceId = ws },
			cut: cutMCPServer, keyring: keyring,
		},
		mcpServers: resource[agentsv1.MCPServer, *agentsv1.MCPServer]{
			client: client, kind: "mcp_server", label: "mcp server",
			key: (*agentsv1.MCPServer).GetId,
			own: func(m *agentsv1.MCPServer, ws string) { m.WorkspaceId = ws },
			cut: cutMCPServer, keyring: keyring,
		},
		remoteAgents: resource[agentsv1.RemoteAgent, *agentsv1.RemoteAgent]{
			client: client, kind: "remote_agent", label: "remote agent",
			key: (*agentsv1.RemoteAgent).GetId,
			own: func(m *agentsv1.RemoteAgent, ws string) { m.WorkspaceId = ws },
		},
		daemonRuntimes: resource[agentsv1.DaemonRuntime, *agentsv1.DaemonRuntime]{
			client: client, kind: "daemon_runtime", label: "daemon runtime",
			key: (*agentsv1.DaemonRuntime).GetId,
			own: func(m *agentsv1.DaemonRuntime, ws string) { m.WorkspaceId = ws },
		},
		channels: resource[agentsv1.AgentChannel, *agentsv1.AgentChannel]{
			client: client, kind: "channel", label: "channel",
			key: (*agentsv1.AgentChannel).GetName,
			own: func(m *agentsv1.AgentChannel, ws string) { m.WorkspaceId = ws },
		},
		modelProviders: resource[agentsv1.ModelProvider, *agentsv1.ModelProvider]{
			client: client, kind: "model_provider", label: "model provider",
			key: (*agentsv1.ModelProvider).GetName,
			own: func(m *agentsv1.ModelProvider, ws string) { m.WorkspaceId = ws },
		},
		modelGroups: resource[agentsv1.ModelGroup, *agentsv1.ModelGroup]{
			client: client, kind: "model_group", label: "model group",
			key: (*agentsv1.ModelGroup).GetGroupId,
			own: func(m *agentsv1.ModelGroup, ws string) { m.WorkspaceId = ws },
		},
		notifyGroups: resource[agentsv1.NotifyGroup, *agentsv1.NotifyGroup]{
			client: client, kind: "notify_group", label: "notify group",
			key: (*agentsv1.NotifyGroup).GetName,
			own: func(m *agentsv1.NotifyGroup, ws string) { m.WorkspaceId = ws },
		},
	}
}

// SealCredentials seals what versions without sealing stored. Any number of Pods
// may do it, at any time.
func (s *Store) SealCredentials(ctx context.Context) error {
	return errors.Join(s.globalMCP.seal(ctx), s.mcpServers.seal(ctx))
}

// SealTask has the janitor do it, too: during an upgrade, Pods of the earlier
// version go on storing after the last of the new ones has started.
func (s *Store) SealTask() postgres.CleanupTask {
	return postgres.CleanupTask{Name: "credentials that are not sealed", Run: func(ctx context.Context, _ *sql.Conn) (int64, error) {
		return 0, s.SealCredentials(ctx)
	}}
}

func mapError(label, workspaceID, key string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		err = configrepo.ErrAlreadyExists
	} else if ent.IsNotFound(err) {
		err = configrepo.ErrNotFound
	}
	return fmt.Errorf("%s %q (workspace %q): %w", label, key, workspaceID, err)
}

// --- Agents ---

func agentError(workspaceID, agentID string, err error) error {
	return mapError("agent", workspaceID, agentID, err)
}

func decodeAgent(row *ent.Agent) (*agentsv1.Agent, error) {
	a := &agentsv1.Agent{}
	if err := postgres.DecodeSpec(row.Spec, a); err != nil {
		return nil, fmt.Errorf("unmarshal agent %q (workspace %q): %w", row.AgentID, row.WorkspaceID, err)
	}
	return a, nil
}

// findAgents returns the matching agents in the order they were created.
func (s *Store) findAgents(ctx context.Context, where ...predicate.Agent) ([]*agentsv1.Agent, error) {
	rows, err := s.client.Agent.Query().Where(where...).Order(entagent.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	out := make([]*agentsv1.Agent, 0, len(rows))
	for _, row := range rows {
		a, err := decodeAgent(row)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Store) ListAgents(ctx context.Context, workspaceID string) ([]*agentsv1.Agent, error) {
	return s.findAgents(ctx, entagent.WorkspaceID(workspaceID))
}

func (s *Store) ListAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.Agent, error) {
	return s.findAgents(ctx)
}

func (s *Store) GetAgent(ctx context.Context, workspaceID, agentID string) (*agentsv1.Agent, error) {
	return getAgent(ctx, s.client.Agent, workspaceID, agentID)
}

func getAgent(ctx context.Context, agents *ent.AgentClient, workspaceID, agentID string) (*agentsv1.Agent, error) {
	if agentID == "" {
		return nil, configrepo.ErrMissingAgentID
	}
	row, err := agents.Query().Where(entagent.WorkspaceID(workspaceID), entagent.AgentID(agentID)).Only(ctx)
	if err != nil {
		return nil, agentError(workspaceID, agentID, err)
	}
	return decodeAgent(row)
}

func (s *Store) CreateAgent(ctx context.Context, workspaceID string, agent *agentsv1.Agent) (*agentsv1.Agent, error) {
	id := agent.GetAgentId()
	if id == "" {
		return nil, configrepo.ErrMissingAgentID
	}
	clone := proto.Clone(agent).(*agentsv1.Agent)
	clone.WorkspaceId = workspaceID
	spec, err := postgres.EncodeSpec(clone)
	if err != nil {
		return nil, agentError(workspaceID, id, err)
	}
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		if err := tx.Agent.Create().
			SetWorkspaceID(workspaceID).SetAgentID(id).
			SetName(clone.GetName()).SetVersion(clone.GetVersion()).SetNillableDeletedAt(deletedAt(clone)).SetSpec(spec).
			Exec(ctx); err != nil {
			return err
		}
		return checkAgents(ctx, tx, workspaceID)
	})
	if err != nil {
		return nil, agentError(workspaceID, id, err)
	}
	return clone, nil
}

const limitOfAgents = agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS

func countAgents(agents *ent.AgentClient, workspaceID string) func(context.Context) (int, error) {
	return agents.Query().Where(entagent.WorkspaceID(workspaceID), entagent.DeletedAtIsNil()).Count
}

// checkAgents refuses what the transaction did if the workspace has too many
// agents now.
func checkAgents(ctx context.Context, tx *ent.Tx, workspaceID string) error {
	return quotapostgres.Check(ctx, tx, workspaceID, limitOfAgents, workspaceID, countAgents(tx.Agent, workspaceID))
}

func (s *Store) RoomForAgent(ctx context.Context, workspaceID string) error {
	limit, err := quotapostgres.New(s.client).Limit(ctx, workspaceID, limitOfAgents)
	if err != nil || limit.Unlimited {
		return err
	}
	n, err := countAgents(s.client.Agent, workspaceID)(ctx)
	if err != nil {
		return fmt.Errorf("count agents: %w", err)
	}
	return limit.Check(limitOfAgents, int64(n))
}

// deletedAt is the value of the column for an agent.
func deletedAt(agent *agentsv1.Agent) *time.Time {
	if !configrepo.IsDeleted(agent) {
		return nil
	}
	at := postgres.Now()
	if agent.GetDeletedAt() != nil {
		at = agent.GetDeletedAt().AsTime()
	}
	return &at
}

// replaceAgent stores clone over the agent with its ID that also matches
// where, and reports whether there was one.
func replaceAgent(ctx context.Context, agents *ent.AgentClient, workspaceID string, clone *agentsv1.Agent, where ...predicate.Agent) (bool, error) {
	spec, err := postgres.EncodeSpec(clone)
	if err != nil {
		return false, agentError(workspaceID, clone.GetAgentId(), err)
	}
	update := agents.Update().
		Where(entagent.WorkspaceID(workspaceID), entagent.AgentID(clone.GetAgentId())).Where(where...).
		SetName(clone.GetName()).SetVersion(clone.GetVersion()).SetSpec(spec)
	if at := deletedAt(clone); at != nil {
		update.SetDeletedAt(*at)
	} else {
		update.ClearDeletedAt()
	}
	n, err := update.Save(ctx)
	if err != nil {
		return false, agentError(workspaceID, clone.GetAgentId(), err)
	}
	return n > 0, nil
}

func (s *Store) UpdateAgent(ctx context.Context, workspaceID string, agent *agentsv1.Agent) (*agentsv1.Agent, error) {
	if agent.GetAgentId() == "" {
		return nil, configrepo.ErrMissingAgentID
	}
	clone := proto.Clone(agent).(*agentsv1.Agent)
	clone.WorkspaceId = workspaceID
	found, err := replaceAgent(ctx, s.client.Agent, workspaceID, clone)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, agentError(workspaceID, clone.GetAgentId(), configrepo.ErrNotFound)
	}
	return clone, nil
}

func (s *Store) UpdateAgentCAS(ctx context.Context, workspaceID string, agent *agentsv1.Agent, expectedVersion int64) (*agentsv1.Agent, error) {
	return updateAgentCAS(ctx, s.client.Agent, workspaceID, agent, expectedVersion)
}

func (s *Store) RestoreAgentCAS(ctx context.Context, workspaceID string, agent *agentsv1.Agent, expectedVersion int64) (*agentsv1.Agent, error) {
	var restored *agentsv1.Agent
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) (err error) {
		if restored, err = updateAgentCAS(ctx, tx.Agent, workspaceID, agent, expectedVersion); err != nil {
			return err
		}
		return checkAgents(ctx, tx, workspaceID)
	})
	if err != nil {
		return nil, err
	}
	return restored, nil
}

func updateAgentCAS(ctx context.Context, agents *ent.AgentClient, workspaceID string, agent *agentsv1.Agent, expectedVersion int64) (*agentsv1.Agent, error) {
	if agent.GetAgentId() == "" {
		return nil, configrepo.ErrMissingAgentID
	}
	clone := proto.Clone(agent).(*agentsv1.Agent)
	clone.WorkspaceId = workspaceID
	clone.Version = expectedVersion + 1
	found, err := replaceAgent(ctx, agents, workspaceID, clone, entagent.Version(expectedVersion))
	if err != nil {
		return nil, err
	}
	if !found {
		// Another version, or no agent at all.
		if _, err := getAgent(ctx, agents, workspaceID, clone.GetAgentId()); err != nil {
			return nil, err
		}
		return nil, configrepo.ErrVersionConflict
	}
	return clone, nil
}

func (s *Store) DeleteAgent(ctx context.Context, workspaceID, agentID string) error {
	if agentID == "" {
		return configrepo.ErrMissingAgentID
	}
	n, err := s.client.Agent.Delete().Where(entagent.WorkspaceID(workspaceID), entagent.AgentID(agentID)).Exec(ctx)
	if err == nil && n == 0 {
		err = configrepo.ErrNotFound
	}
	if err != nil {
		return agentError(workspaceID, agentID, err)
	}
	return nil
}

func (s *Store) CountAgents(ctx context.Context, workspaceID string) (map[string]int64, error) {
	return postgres.CountByWorkspace(ctx, s.client, "agents", "deleted_at IS NULL", workspaceID)
}

func (s *Store) AgentIDPurged(ctx context.Context, workspaceID, agentID string) (bool, error) {
	return s.client.PurgedAgentID.Query().Where(entpurged.WorkspaceID(workspaceID), entpurged.AgentID(agentID)).Exist(ctx)
}

// --- Global MCP servers: resources without a workspace ---

func (s *Store) ListGlobalMCPServers(ctx context.Context) ([]*agentsv1.MCPServer, error) {
	return s.globalMCP.list(ctx, "")
}

func (s *Store) GetGlobalMCPServer(ctx context.Context, id string) (*agentsv1.MCPServer, error) {
	return s.globalMCP.get(ctx, "", id)
}

func (s *Store) CreateGlobalMCPServer(ctx context.Context, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	return s.globalMCP.create(ctx, "", server)
}

func (s *Store) UpdateGlobalMCPServer(ctx context.Context, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	return s.globalMCP.update(ctx, "", server)
}

func (s *Store) DeleteGlobalMCPServer(ctx context.Context, id string) error {
	return s.globalMCP.delete(ctx, "", id)
}

// --- MCP servers ---

func (s *Store) ListMCPServers(ctx context.Context, workspaceID string) ([]*agentsv1.MCPServer, error) {
	return s.mcpServers.list(ctx, workspaceID)
}

func (s *Store) ListMCPServersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.MCPServer, error) {
	return s.mcpServers.all(ctx)
}

func (s *Store) GetMCPServer(ctx context.Context, workspaceID, id string) (*agentsv1.MCPServer, error) {
	return s.mcpServers.get(ctx, workspaceID, id)
}

func (s *Store) CreateMCPServer(ctx context.Context, workspaceID string, in *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	return s.mcpServers.create(ctx, workspaceID, in)
}

func (s *Store) UpdateMCPServer(ctx context.Context, workspaceID string, in *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	return s.mcpServers.update(ctx, workspaceID, in)
}

func (s *Store) DeleteMCPServer(ctx context.Context, workspaceID, id string) error {
	return s.mcpServers.delete(ctx, workspaceID, id)
}

// --- Remote agents ---

func (s *Store) ListRemoteAgents(ctx context.Context, workspaceID string) ([]*agentsv1.RemoteAgent, error) {
	return s.remoteAgents.list(ctx, workspaceID)
}

func (s *Store) ListRemoteAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.RemoteAgent, error) {
	return s.remoteAgents.all(ctx)
}

func (s *Store) GetRemoteAgent(ctx context.Context, workspaceID, id string) (*agentsv1.RemoteAgent, error) {
	return s.remoteAgents.get(ctx, workspaceID, id)
}

func (s *Store) CreateRemoteAgent(ctx context.Context, workspaceID string, in *agentsv1.RemoteAgent) (*agentsv1.RemoteAgent, error) {
	return s.remoteAgents.create(ctx, workspaceID, in)
}

func (s *Store) UpdateRemoteAgent(ctx context.Context, workspaceID string, in *agentsv1.RemoteAgent) (*agentsv1.RemoteAgent, error) {
	return s.remoteAgents.update(ctx, workspaceID, in)
}

func (s *Store) DeleteRemoteAgent(ctx context.Context, workspaceID, id string) error {
	return s.remoteAgents.delete(ctx, workspaceID, id)
}

// --- Daemon runtimes ---

func (s *Store) ListDaemonRuntimes(ctx context.Context, workspaceID string) ([]*agentsv1.DaemonRuntime, error) {
	return s.daemonRuntimes.list(ctx, workspaceID)
}

func (s *Store) ListDaemonRuntimesAcrossWorkspaces(ctx context.Context) ([]*agentsv1.DaemonRuntime, error) {
	return s.daemonRuntimes.all(ctx)
}

func (s *Store) GetDaemonRuntime(ctx context.Context, workspaceID, id string) (*agentsv1.DaemonRuntime, error) {
	return s.daemonRuntimes.get(ctx, workspaceID, id)
}

func (s *Store) CreateDaemonRuntime(ctx context.Context, workspaceID string, in *agentsv1.DaemonRuntime) (*agentsv1.DaemonRuntime, error) {
	return s.daemonRuntimes.create(ctx, workspaceID, in)
}

func (s *Store) UpdateDaemonRuntime(ctx context.Context, workspaceID string, in *agentsv1.DaemonRuntime) (*agentsv1.DaemonRuntime, error) {
	return s.daemonRuntimes.update(ctx, workspaceID, in)
}

func (s *Store) DeleteDaemonRuntime(ctx context.Context, workspaceID, id string) error {
	return s.daemonRuntimes.delete(ctx, workspaceID, id)
}

// --- Channels ---

func (s *Store) ListChannels(ctx context.Context, workspaceID string) ([]*agentsv1.AgentChannel, error) {
	return s.channels.list(ctx, workspaceID)
}

func (s *Store) ListChannelsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.AgentChannel, error) {
	return s.channels.all(ctx)
}

func (s *Store) GetChannel(ctx context.Context, workspaceID, name string) (*agentsv1.AgentChannel, error) {
	return s.channels.get(ctx, workspaceID, name)
}

func (s *Store) CreateChannel(ctx context.Context, workspaceID string, in *agentsv1.AgentChannel) (*agentsv1.AgentChannel, error) {
	return s.channels.create(ctx, workspaceID, in)
}

func (s *Store) UpdateChannel(ctx context.Context, workspaceID string, in *agentsv1.AgentChannel) (*agentsv1.AgentChannel, error) {
	return s.channels.update(ctx, workspaceID, in)
}

func (s *Store) DeleteChannel(ctx context.Context, workspaceID, name string) error {
	return s.channels.delete(ctx, workspaceID, name)
}

// --- Model providers ---

func (s *Store) ListModelProviders(ctx context.Context, workspaceID string) ([]*agentsv1.ModelProvider, error) {
	return s.modelProviders.list(ctx, workspaceID)
}

func (s *Store) ListModelProvidersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.ModelProvider, error) {
	return s.modelProviders.all(ctx)
}

func (s *Store) GetModelProvider(ctx context.Context, workspaceID, name string) (*agentsv1.ModelProvider, error) {
	return s.modelProviders.get(ctx, workspaceID, name)
}

func (s *Store) CreateModelProvider(ctx context.Context, workspaceID string, in *agentsv1.ModelProvider) (*agentsv1.ModelProvider, error) {
	return s.modelProviders.create(ctx, workspaceID, in)
}

func (s *Store) UpdateModelProvider(ctx context.Context, workspaceID string, in *agentsv1.ModelProvider) (*agentsv1.ModelProvider, error) {
	return s.modelProviders.update(ctx, workspaceID, in)
}

func (s *Store) DeleteModelProvider(ctx context.Context, workspaceID, name string) error {
	return s.modelProviders.delete(ctx, workspaceID, name)
}

// --- Model groups ---

func (s *Store) ListModelGroups(ctx context.Context, workspaceID string) ([]*agentsv1.ModelGroup, error) {
	return s.modelGroups.list(ctx, workspaceID)
}

func (s *Store) ListModelGroupsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.ModelGroup, error) {
	return s.modelGroups.all(ctx)
}

func (s *Store) GetModelGroup(ctx context.Context, workspaceID, groupID string) (*agentsv1.ModelGroup, error) {
	return s.modelGroups.get(ctx, workspaceID, groupID)
}

func (s *Store) CreateModelGroup(ctx context.Context, workspaceID string, in *agentsv1.ModelGroup) (*agentsv1.ModelGroup, error) {
	if in.GetGroupId() == "" {
		in = proto.Clone(in).(*agentsv1.ModelGroup)
		in.GroupId = uuid.NewString()
	}
	return s.modelGroups.create(ctx, workspaceID, in)
}

func (s *Store) UpdateModelGroup(ctx context.Context, workspaceID string, in *agentsv1.ModelGroup) (*agentsv1.ModelGroup, error) {
	return s.modelGroups.update(ctx, workspaceID, in)
}

func (s *Store) DeleteModelGroup(ctx context.Context, workspaceID, groupID string) error {
	return s.modelGroups.delete(ctx, workspaceID, groupID)
}

// --- Notify groups ---

func (s *Store) ListNotifyGroups(ctx context.Context, workspaceID string) ([]*agentsv1.NotifyGroup, error) {
	return s.notifyGroups.list(ctx, workspaceID)
}

func (s *Store) ListNotifyGroupsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.NotifyGroup, error) {
	return s.notifyGroups.all(ctx)
}

func (s *Store) GetNotifyGroup(ctx context.Context, workspaceID, name string) (*agentsv1.NotifyGroup, error) {
	return s.notifyGroups.get(ctx, workspaceID, name)
}

func (s *Store) CreateNotifyGroup(ctx context.Context, workspaceID string, in *agentsv1.NotifyGroup) (*agentsv1.NotifyGroup, error) {
	return s.notifyGroups.create(ctx, workspaceID, in)
}

func (s *Store) UpdateNotifyGroup(ctx context.Context, workspaceID string, in *agentsv1.NotifyGroup) (*agentsv1.NotifyGroup, error) {
	return s.notifyGroups.update(ctx, workspaceID, in)
}

func (s *Store) DeleteNotifyGroup(ctx context.Context, workspaceID, name string) error {
	return s.notifyGroups.delete(ctx, workspaceID, name)
}
