package service

import (
	"context"
	"strings"

	appconfig "go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/auth"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type ConfigStatusProvider interface {
	configrepo.AgentRepository
	configrepo.MCPServerRepository
	configrepo.RemoteAgentRepository
	configrepo.ChannelRepository
	ActiveBackendName() string
}

// CountListers aggregates totals across all workspaces, used by /status.
type CountListers interface {
	ListAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.Agent, error)
	ListMCPServersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.MCPServer, error)
	ListRemoteAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.RemoteAgent, error)
	ListChannelsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.AgentChannel, error)
}

type StatusService struct {
	cfg   *appconfig.AppConfig
	store ConfigStatusProvider
}

type StatusResponse struct {
	Service string        `json:"service"`
	Storage StorageStatus `json:"storage"`
}

type StorageStatus struct {
	ConfiguredBackend string `json:"configured_backend"`
	ActiveBackend     string `json:"active_backend"`
	Persistent        bool   `json:"persistent"`
	MongoDatabase     string `json:"mongo_database,omitempty"`
	// Collections counts what all workspaces have together, so only a global
	// admin gets it.
	Collections *ConfigEntityCounts `json:"collections,omitempty"`
}

type ConfigEntityCounts struct {
	Agents       int `json:"agents"`
	MCPServers   int `json:"mcp_servers"`
	RemoteAgents int `json:"remote_agents"`
	Channels     int `json:"channels"`
}

func NewStatusService(cfg *appconfig.AppConfig, store ConfigStatusProvider) *StatusService {
	return &StatusService{
		cfg:   cfg,
		store: store,
	}
}

func (s *StatusService) Status(ctx context.Context) (StatusResponse, error) {
	active := s.store.ActiveBackendName()
	storage := StorageStatus{
		ConfiguredBackend: configuredBackend(s.cfg),
		ActiveBackend:     active,
		Persistent:        active == "mongo" || active == "postgres",
	}
	if active == "mongo" || storage.ConfiguredBackend == "mongo" {
		storage.MongoDatabase = mongoDatabase(s.cfg)
	}
	if auth.IsAdmin(ctx) {
		counts, err := s.counts(ctx)
		if err != nil {
			return StatusResponse{}, err
		}
		storage.Collections = counts
	}
	return StatusResponse{Service: "butter", Storage: storage}, nil
}

func (s *StatusService) counts(ctx context.Context) (*ConfigEntityCounts, error) {
	agents, err := s.store.ListAgentsAcrossWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	mcpServers, err := s.store.ListMCPServersAcrossWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	remoteAgents, err := s.store.ListRemoteAgentsAcrossWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	channels, err := s.store.ListChannelsAcrossWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	return &ConfigEntityCounts{
		Agents: len(agents), MCPServers: len(mcpServers), RemoteAgents: len(remoteAgents), Channels: len(channels),
	}, nil
}

func configuredBackend(cfg *appconfig.AppConfig) string {
	if cfg == nil {
		return "mongo"
	}
	backend := strings.TrimSpace(strings.ToLower(cfg.StorageBackend))
	if backend == "" {
		return "mongo"
	}
	return backend
}

func mongoDatabase(cfg *appconfig.AppConfig) string {
	if cfg == nil || strings.TrimSpace(cfg.MongoDB) == "" {
		return "butter"
	}
	return cfg.MongoDB
}
