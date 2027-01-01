package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"

	internalagent "go.orx.me/apps/butter/internal/agent"
	"go.orx.me/apps/butter/internal/mcpoauth"
	"go.orx.me/apps/butter/internal/netguard"
	"go.orx.me/apps/butter/internal/repo/auth"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	mcpoauthrepo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type MCPServerServiceServer struct {
	repo         configrepo.MCPServerRepository
	runtime      ConfigRuntime
	oauthService *mcpoauth.Service
	httpFactory  internalagent.MCPHTTPClientFactory
	wsRepo       workspacerepo.Repository
	gatewayKeys  gatewayKeyCleaner
}

// gatewayKeyCleaner takes a server out of the gateway keys of its workspace.
type gatewayKeyCleaner interface {
	RemoveServer(ctx context.Context, workspaceID, serverID string) error
}

const globalMCPPresetMetadataKey = "butter.global_mcp_preset_id"

func NewMCPServerServiceServer(repo configrepo.MCPServerRepository) *MCPServerServiceServer {
	return &MCPServerServiceServer{repo: repo}
}

func (s *MCPServerServiceServer) SetRuntime(runtime ConfigRuntime) {
	s.runtime = runtime
}

// SetWorkspaceRepo wires workspace memberships: only owners and admins may change
// how long the MCP Gateway keeps its records.
func (s *MCPServerServiceServer) SetWorkspaceRepo(repo workspacerepo.Repository) { s.wsRepo = repo }

// SetGatewayKeys wires the keys that may name a server.
func (s *MCPServerServiceServer) SetGatewayKeys(keys gatewayKeyCleaner) { s.gatewayKeys = keys }

func (s *MCPServerServiceServer) managesWorkspace(ctx context.Context, workspaceID string) bool {
	return requireWorkspaceManageRole(ctx, s.wsRepo, workspaceID, "mcp_server") == nil
}

func (s *MCPServerServiceServer) SetOAuthService(service *mcpoauth.Service) {
	s.oauthService = service
}

func (s *MCPServerServiceServer) SetMCPHTTPClientFactory(factory internalagent.MCPHTTPClientFactory) {
	s.httpFactory = factory
}

func validateMCPServerConfig(server *agentsv1.MCPServer) error {
	if server == nil {
		return connectx.RequiredArgument("mcp_server")
	}
	if !isRemoteMCPTransport(server.GetTransport()) {
		return connectx.InvalidArgument("mcp_server.transport", fmt.Sprintf("unsupported MCP transport %s", server.GetTransport()))
	}
	if strings.TrimSpace(server.GetUrl()) == "" {
		return connectx.RequiredArgument("mcp_server.url")
	}
	if err := validateHTTPURL("mcp_server.url", server.GetUrl()); err != nil {
		return err
	}
	for i, name := range server.GetEagerTools() {
		if strings.TrimSpace(name) == "" {
			return connectx.InvalidArgument(fmt.Sprintf("mcp_server.eager_tools[%d]", i), "tool name must not be empty")
		}
	}
	if days := server.GetGatewayLogRetentionDays(); days < 0 || days > 365 {
		return connectx.InvalidArgument("mcp_server.gateway_log_retention_days", "must be from 1 to 365, or 0 for the default")
	}
	authType := mcpoauth.AuthType(server)
	if authType != agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2 {
		return nil
	}
	oauth := server.GetAuth().GetOauth2()
	if oauth == nil {
		return connectx.RequiredArgument("mcp_server.auth.oauth2")
	}
	if strings.TrimSpace(oauth.GetClientSecret()) != "" && strings.TrimSpace(oauth.GetClientId()) == "" {
		return connectx.InvalidArgument("mcp_server.auth.oauth2.client_id", "client_id is required when client_secret is set")
	}
	for field, value := range map[string]string{
		"mcp_server.auth.oauth2.authorization_url":        oauth.GetAuthorizationUrl(),
		"mcp_server.auth.oauth2.token_url":                oauth.GetTokenUrl(),
		"mcp_server.auth.oauth2.resource_metadata_url":    oauth.GetResourceMetadataUrl(),
		"mcp_server.auth.oauth2.authorization_server_url": oauth.GetAuthorizationServerUrl(),
		"mcp_server.auth.oauth2.resource":                 oauth.GetResource(),
	} {
		if strings.TrimSpace(value) == "" {
			continue
		}
		if err := validateHTTPURL(field, value); err != nil {
			return err
		}
	}
	return nil
}

var newMCPServerID = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// validateNewMCPServerID keeps IDs fit for the address of the MCP Gateway. Servers
// that have another one stay as they are.
func validateNewMCPServerID(id string) error {
	if !newMCPServerID.MatchString(id) {
		return connectx.InvalidArgument("mcp_server.id", "must be 1 to 64 lower-case letters, digits and hyphens")
	}
	return nil
}

// validateMCPServerInput is validateMCPServerConfig for a server that is going to
// be stored. A hidden credential that a client sends back as it was shown must not
// replace the real one.
func validateMCPServerInput(server *agentsv1.MCPServer) error {
	if err := validateMCPServerConfig(server); err != nil {
		return err
	}
	names := map[string]string{}
	for name := range server.GetHeaders() {
		same := http.CanonicalHeaderKey(name)
		if other, ok := names[same]; ok {
			return connectx.InvalidArgument("mcp_server.headers", fmt.Sprintf("%q and %q are the same header", min(name, other), max(name, other)))
		}
		names[same] = name
	}
	const masked = "is ***, which stands for a value that is not shown; give the value itself, or keep the stored one with UpdateMCPServerKeepingCredentials"
	for name, value := range server.GetHeaders() {
		if strings.TrimSpace(value) == redactedHeaderValue {
			return connectx.InvalidArgument("mcp_server.headers", fmt.Sprintf("%q %s", name, masked))
		}
	}
	if strings.TrimSpace(server.GetAuth().GetOauth2().GetClientSecret()) == redactedHeaderValue {
		return connectx.InvalidArgument("mcp_server.auth.oauth2.client_secret", masked)
	}
	return nil
}

func isRemoteMCPTransport(t agentsv1.MCPServerTransport) bool {
	return t == agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP ||
		t == agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_SSE
}

func validateHTTPURL(field, raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return connectx.InvalidArgument(field, "must be an absolute http or https URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return connectx.InvalidArgument(field, "must use http or https")
	}
	return nil
}

func (s *MCPServerServiceServer) ListMCPServers(ctx context.Context, _ *connect.Request[agentsv1.ListMCPServersRequest]) (*connect.Response[agentsv1.ListMCPServersResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	servers, err := s.repo.ListMCPServers(ctx, wsID)
	if err != nil {
		return nil, toConnectError(err)
	}
	shown := make([]*agentsv1.MCPServer, 0, len(servers))
	for _, server := range servers {
		shown = append(shown, hideMCPCredentials(server))
	}
	return connect.NewResponse(&agentsv1.ListMCPServersResponse{McpServers: shown}), nil
}

func (s *MCPServerServiceServer) GetMCPServer(ctx context.Context, req *connect.Request[agentsv1.GetMCPServerRequest]) (*connect.Response[agentsv1.GetMCPServerResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	m, err := s.repo.GetMCPServer(ctx, wsID, req.Msg.GetId())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&agentsv1.GetMCPServerResponse{McpServer: hideMCPCredentials(m)}), nil
}

func MarkInstalledGlobalMCPPreset(server *agentsv1.MCPServer, presetID string) {
	if server == nil || strings.TrimSpace(presetID) == "" {
		return
	}
	if server.Metadata == nil {
		server.Metadata = map[string]string{}
	}
	server.Metadata[globalMCPPresetMetadataKey] = presetID
}

// redactedHeaderValue stands for a stored credential in what the API returns. The
// names of headers stay, so users see what is configured.
const redactedHeaderValue = "***"

// hideMCPCredentials returns the server as the API shows it: nobody reads a stored
// credential back, whatever their role, since with it they could go to the server
// past the MCP Gateway. A client_secret is shown as ***, not as empty: older apps
// send the whole server back, and would delete the secret.
func hideMCPCredentials(server *agentsv1.MCPServer) *agentsv1.MCPServer {
	if server == nil {
		return nil
	}
	clone := proto.Clone(server).(*agentsv1.MCPServer)
	if oauth := clone.GetAuth().GetOauth2(); oauth.GetClientSecret() != "" {
		oauth.ClientSecret = redactedHeaderValue
	}
	for name := range clone.Headers {
		clone.Headers[name] = redactedHeaderValue
	}
	return clone
}

func (s *MCPServerServiceServer) CreateMCPServer(ctx context.Context, req *connect.Request[agentsv1.CreateMCPServerRequest]) (*connect.Response[agentsv1.CreateMCPServerResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	server := req.Msg.GetMcpServer()
	if err := validateMCPServerInput(server); err != nil {
		return nil, err
	}
	if err := validateNewMCPServerID(server.GetId()); err != nil {
		return nil, err
	}
	if server.GatewayLogRetentionDays != nil && !s.managesWorkspace(ctx, wsID) {
		server.GatewayLogRetentionDays = nil
	}
	m, err := s.create(ctx, wsID, server)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.CreateMCPServerResponse{McpServer: hideMCPCredentials(m)}), nil
}

// create stores a new server. Presets keep the ID they have, and come with the
// retention that a global admin chose.
func (s *MCPServerServiceServer) create(ctx context.Context, wsID string, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	logger := log.FromContext(ctx)
	logger.Info("creating mcp server",
		"workspace_id", wsID,
		"name", server.GetName(),
		"transport", server.GetTransport().String(),
	)
	m, err := mutateWithRuntime(
		func() (*agentsv1.MCPServer, error) {
			m, err := s.repo.CreateMCPServer(ctx, wsID, server)
			if err != nil {
				return nil, err
			}
			if err := s.endEarlierAccess(ctx, wsID, m.GetId()); err != nil {
				return nil, errors.Join(err, s.repo.DeleteMCPServer(ctx, wsID, m.GetId()))
			}
			return m, nil
		},
		func() error {
			return s.reloadRuntime(ctx)
		},
		func() error {
			if err := s.repo.DeleteMCPServer(ctx, wsID, server.GetId()); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("create mcp server failed", "workspace_id", wsID, "name", server.GetName(), "err", err)
		return nil, toConnectError(err)
	}
	logger.Info("mcp server created", "workspace_id", wsID, "id", m.GetId(), "name", m.GetName())
	return m, nil
}

// endEarlierAccess ends what was given for an earlier server with the ID of one
// that was just created, for which it was not meant: an authorization that a user
// finished after that server was deleted, and the grants of gateway keys. The ID
// was free a moment ago, so nothing there is for the new server.
func (s *MCPServerServiceServer) endEarlierAccess(ctx context.Context, wsID, id string) error {
	if s.oauthService != nil {
		if err := s.oauthService.Disconnect(ctx, wsID, id); err != nil {
			return err
		}
	}
	if s.gatewayKeys != nil {
		return s.gatewayKeys.RemoveServer(ctx, wsID, id)
	}
	return nil
}

func (s *MCPServerServiceServer) UpdateMCPServer(ctx context.Context, req *connect.Request[agentsv1.UpdateMCPServerRequest]) (*connect.Response[agentsv1.UpdateMCPServerResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if err := validateMCPServerInput(req.Msg.GetMcpServer()); err != nil {
		return nil, err
	}
	prev, err := s.repo.GetMCPServer(ctx, wsID, req.Msg.GetMcpServer().GetId())
	if err != nil {
		return nil, toConnectError(err)
	}
	m, err := s.applyMCPServerUpdate(ctx, wsID, prev, req.Msg.GetMcpServer())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.UpdateMCPServerResponse{McpServer: m}), nil
}

// UpdateMCPServerKeepingCredentials is UpdateMCPServer for a caller that
// cannot read the credentials it wants to keep (see the proto). It is a method
// of its own so that a server without it answers Unimplemented instead of
// ignoring the keep fields of an UpdateMCPServerRequest and deleting what the
// caller meant to keep.
func (s *MCPServerServiceServer) UpdateMCPServerKeepingCredentials(ctx context.Context, req *connect.Request[agentsv1.UpdateMCPServerKeepingCredentialsRequest]) (*connect.Response[agentsv1.UpdateMCPServerKeepingCredentialsResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if oauth := req.Msg.GetMcpServer().GetAuth().GetOauth2(); req.Msg.GetKeepOauthClientSecret() && oauth.GetClientSecret() == redactedHeaderValue {
		// The caller sends the server back as it was shown, and says in so many
		// words that it does not mean to change the secret.
		oauth.ClientSecret = ""
	}
	if err := validateMCPServerInput(req.Msg.GetMcpServer()); err != nil {
		return nil, err
	}
	prev, err := s.repo.GetMCPServer(ctx, wsID, req.Msg.GetMcpServer().GetId())
	if err != nil {
		return nil, toConnectError(err)
	}
	next, err := keepStoredMCPCredentials(prev, req.Msg)
	if err != nil {
		return nil, err
	}
	if err := validateMCPServerConfig(next); err != nil {
		return nil, err
	}
	m, err := s.applyMCPServerUpdate(ctx, wsID, prev, next)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.UpdateMCPServerKeepingCredentialsResponse{McpServer: m}), nil
}

// applyMCPServerUpdate stores next over prev and reloads the runtime, undoing
// the store when the reload fails.
func (s *MCPServerServiceServer) applyMCPServerUpdate(ctx context.Context, wsID string, prev, next *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	logger := log.FromContext(ctx)
	// Who could shorten the retention could shorten the record of their own calls.
	if next.GatewayLogRetentionDays == nil ||
		next.GetGatewayLogRetentionDays() != prev.GetGatewayLogRetentionDays() && !s.managesWorkspace(ctx, wsID) {
		next = proto.Clone(next).(*agentsv1.MCPServer)
		next.GatewayLogRetentionDays = prev.GatewayLogRetentionDays
	}
	logger.Info("updating mcp server", "workspace_id", wsID, "id", next.GetId(), "name", next.GetName())
	m, err := mutateWithRuntime(
		func() (*agentsv1.MCPServer, error) {
			return s.repo.UpdateMCPServer(ctx, wsID, next)
		},
		func() error {
			return s.reloadRuntime(ctx)
		},
		func() error {
			if _, err := s.repo.UpdateMCPServer(ctx, wsID, proto.Clone(prev).(*agentsv1.MCPServer)); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("update mcp server failed", "workspace_id", wsID, "id", next.GetId(), "err", err)
		return nil, toConnectError(err)
	}
	logger.Info("mcp server updated", "workspace_id", wsID, "id", m.GetId(), "name", m.GetName())
	return hideMCPCredentials(m), nil
}

// keepStoredMCPCredentials builds the server an update stores when it keeps
// credentials the caller never saw (reads of an installed global preset hide
// them). It is the request's whole server plus the named stored credentials;
// nothing is inferred from mask values. The installed-preset marker is carried
// over from the stored server, so a caller cannot strip it to read the kept
// credentials back through an unredacted read. Nor can it have them sent to an
// address of its own: they are kept only as long as they go where they went.
func keepStoredMCPCredentials(prev *agentsv1.MCPServer, req *agentsv1.UpdateMCPServerKeepingCredentialsRequest) (*agentsv1.MCPServer, error) {
	next := proto.Clone(req.GetMcpServer()).(*agentsv1.MCPServer)
	if prev.GetUrl() == "" && (len(req.GetKeepHeaderKeys()) > 0 || req.GetKeepOauthClientSecret()) {
		return nil, connectx.InvalidArgument("keep_header_keys", "the stored credentials cannot be read any more; enter them again")
	}
	address := netguard.AddressOf(prev.GetUrl())
	moved := !address.Covers(netguard.AddressOf(next.GetUrl()))
	if moved && len(req.GetKeepHeaderKeys()) > 0 {
		return nil, connectx.InvalidArgument("keep_header_keys", fmt.Sprintf("the stored headers are for %s; give them again for another address", address))
	}
	for _, key := range req.GetKeepHeaderKeys() {
		stored, ok := prev.GetHeaders()[key]
		if !ok {
			return nil, connectx.InvalidArgument("keep_header_keys", fmt.Sprintf("header %q is not stored on this server", key))
		}
		if stored == redactedHeaderValue {
			return nil, connectx.InvalidArgument("keep_header_keys", fmt.Sprintf("header %q was overwritten with *** by an earlier version; give its value again, or install the preset again", key))
		}
		for given := range req.GetMcpServer().GetHeaders() {
			if http.CanonicalHeaderKey(given) == http.CanonicalHeaderKey(key) {
				return nil, connectx.InvalidArgument("keep_header_keys", fmt.Sprintf("header %q is both kept and given a value", key))
			}
		}
		if next.Headers == nil {
			next.Headers = map[string]string{}
		}
		next.Headers[key] = stored
	}
	if req.GetKeepOauthClientSecret() {
		oauth := next.GetAuth().GetOauth2()
		if mcpoauth.AuthType(next) != agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2 || oauth == nil {
			return nil, connectx.InvalidArgument("keep_oauth_client_secret", "the server must use OAuth 2.0 to keep a client secret")
		}
		if oauth.GetClientSecret() != "" {
			return nil, connectx.InvalidArgument("keep_oauth_client_secret", "the client secret is both kept and given a value")
		}
		if storedClient := prev.GetAuth().GetOauth2(); storedClient.GetClientSecret() == "" {
			// Nothing stored: keeping it is a no-op, never an error.
		} else if oauth.GetClientId() != storedClient.GetClientId() {
			return nil, connectx.InvalidArgument("keep_oauth_client_secret", "a client secret belongs to its client_id; give the new secret when the client_id changes")
		} else if moved || !sameOAuthEndpoints(oauth, storedClient) {
			return nil, connectx.InvalidArgument("keep_oauth_client_secret", "the stored client secret is for the authorization server it was entered for; give it again when the address of the server or an OAuth URL changes")
		} else {
			oauth.ClientSecret = storedClient.GetClientSecret()
		}
	}
	if marker := prev.GetMetadata()[globalMCPPresetMetadataKey]; marker != "" {
		if next.Metadata == nil {
			next.Metadata = map[string]string{}
		}
		next.Metadata[globalMCPPresetMetadataKey] = marker
	}
	return next, nil
}

// sameOAuthEndpoints reports whether both lead to the same authorization server.
// Any of these URLs can name another one.
func sameOAuthEndpoints(a, b *agentsv1.MCPServerOAuth2Config) bool {
	return a.GetTokenUrl() == b.GetTokenUrl() &&
		a.GetAuthorizationUrl() == b.GetAuthorizationUrl() &&
		a.GetAuthorizationServerUrl() == b.GetAuthorizationServerUrl() &&
		a.GetResourceMetadataUrl() == b.GetResourceMetadataUrl()
}

func (s *MCPServerServiceServer) DeleteMCPServer(ctx context.Context, req *connect.Request[agentsv1.DeleteMCPServerRequest]) (*connect.Response[agentsv1.DeleteMCPServerResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	prev, err := s.repo.GetMCPServer(ctx, wsID, req.Msg.GetId())
	if err != nil {
		return nil, toConnectError(err)
	}
	logger.Info("deleting mcp server", "workspace_id", wsID, "id", req.Msg.GetId(), "name", prev.GetName())

	err = deleteWithRuntime(
		func() error {
			return s.repo.DeleteMCPServer(ctx, wsID, req.Msg.GetId())
		},
		func() error {
			if err := s.reloadRuntime(ctx); err != nil || s.oauthService == nil {
				return err
			}
			// A token left behind would be there for the next server with this ID. If this
			// fails, the server comes back, and the user can try again.
			return s.oauthService.Disconnect(ctx, wsID, req.Msg.GetId())
		},
		func() error {
			if _, err := s.repo.CreateMCPServer(ctx, wsID, proto.Clone(prev).(*agentsv1.MCPServer)); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("delete mcp server failed", "workspace_id", wsID, "id", req.Msg.GetId(), "err", err)
		return nil, toConnectError(err)
	}
	if s.gatewayKeys != nil {
		// Only now, since a deletion that is undone must not cost the keys their
		// access. What is left after a failure ends when a server takes the ID.
		if err := s.gatewayKeys.RemoveServer(ctx, wsID, req.Msg.GetId()); err != nil {
			logger.Warn("gateway keys still name a deleted mcp server", "workspace_id", wsID, "id", req.Msg.GetId(), "err", err)
		}
	}
	logger.Info("mcp server deleted", "workspace_id", wsID, "id", req.Msg.GetId(), "name", prev.GetName())
	return connect.NewResponse(&agentsv1.DeleteMCPServerResponse{}), nil
}

func (s *MCPServerServiceServer) GetMCPServerStatus(ctx context.Context, req *connect.Request[agentsv1.GetMCPServerStatusRequest]) (*connect.Response[agentsv1.GetMCPServerStatusResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	m, err := s.repo.GetMCPServer(ctx, wsID, req.Msg.GetId())
	if err != nil {
		return nil, toConnectError(err)
	}

	status := &agentsv1.MCPServerStatus{
		Id:        m.GetId(),
		Name:      m.GetName(),
		CheckedAt: timestamppb.New(time.Now().UTC()),
	}

	timeout, err := internalagent.MCPTimeout(m)
	if err != nil {
		status.State = agentsv1.MCPServerStatus_STATE_DISCONNECTED
		status.Detail = err.Error()
		status.ToolCount = int32(len(m.GetToolFilter()))
		return connect.NewResponse(&agentsv1.GetMCPServerStatusResponse{Status: status}), nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result, err := internalagent.ProbeMCPServerWithFactory(probeCtx, m, s.mcpHTTPClientFactory())
	if err != nil {
		log.FromContext(ctx).Warn("mcp server probe failed",
			"workspace_id", wsID, "id", m.GetId(), "name", m.GetName(), "err", err)
		status.State = agentsv1.MCPServerStatus_STATE_DISCONNECTED
		status.Detail = err.Error()
		status.ToolCount = int32(len(m.GetToolFilter()))
		return connect.NewResponse(&agentsv1.GetMCPServerStatusResponse{Status: status}), nil
	}
	status.State = agentsv1.MCPServerStatus_STATE_CONNECTED
	status.ToolCount = int32(result.ToolCount)
	return connect.NewResponse(&agentsv1.GetMCPServerStatusResponse{Status: status}), nil
}

func (s *MCPServerServiceServer) ListMCPTools(ctx context.Context, req *connect.Request[agentsv1.ListMCPToolsRequest]) (*connect.Response[agentsv1.ListMCPToolsResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	var servers []*agentsv1.MCPServer
	if id := req.Msg.GetServerId(); id != "" {
		srv, err := s.repo.GetMCPServer(ctx, wsID, id)
		if err != nil {
			return nil, toConnectError(err)
		}
		servers = []*agentsv1.MCPServer{srv}
	} else {
		all, err := s.repo.ListMCPServers(ctx, wsID)
		if err != nil {
			return nil, toConnectError(err)
		}
		servers = all
	}

	resp := &agentsv1.ListMCPToolsResponse{Errors: map[string]string{}}
	for _, srv := range servers {
		timeout, err := internalagent.MCPTimeout(srv)
		if err != nil {
			resp.Errors[srv.GetId()] = err.Error()
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, timeout)
		result, err := internalagent.ProbeMCPServerWithFactory(probeCtx, srv, s.mcpHTTPClientFactory())
		cancel()
		if err != nil {
			resp.Errors[srv.GetId()] = err.Error()
			continue
		}
		for _, t := range result.Tools {
			resp.Tools = append(resp.Tools, &agentsv1.MCPTool{
				Name:        t.Name,
				Description: t.Description,
				ServerId:    srv.GetId(),
				ServerName:  srv.GetName(),
				Allowed:     t.Allowed,
			})
		}
	}
	return connect.NewResponse(resp), nil
}

func (s *MCPServerServiceServer) StartMCPServerOAuth(ctx context.Context, req *connect.Request[agentsv1.StartMCPServerOAuthRequest]) (*connect.Response[agentsv1.StartMCPServerOAuthResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if s.oauthService == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("mcp oauth service is not configured"))
	}
	if strings.TrimSpace(req.Msg.GetServerId()) == "" {
		return nil, connectx.RequiredArgument("server_id")
	}
	srv, err := s.repo.GetMCPServer(ctx, wsID, req.Msg.GetServerId())
	if err != nil {
		return nil, toConnectError(err)
	}
	if err := validateMCPServerConfig(srv); err != nil {
		return nil, err
	}
	userID := "api"
	if user, ok := auth.UserFromContext(ctx); ok {
		userID = user.GetId()
	}
	start, err := s.oauthService.Start(ctx, wsID, userID, srv, req.Msg.GetReturnUrl())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New(err.Error()))
	}
	return connect.NewResponse(&agentsv1.StartMCPServerOAuthResponse{AuthorizationUrl: start.AuthorizationURL, FlowId: start.FlowID}), nil
}

func (s *MCPServerServiceServer) CompleteMCPServerOAuth(ctx context.Context, req *connect.Request[agentsv1.CompleteMCPServerOAuthRequest]) (*connect.Response[agentsv1.CompleteMCPServerOAuthResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if s.oauthService == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("mcp oauth service is not configured"))
	}
	if strings.TrimSpace(req.Msg.GetFlowId()) == "" {
		return nil, connectx.RequiredArgument("flow_id")
	}
	conn, err := s.oauthService.Complete(ctx, wsID, req.Msg.GetFlowId(), req.Msg.GetCode(), req.Msg.GetState())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New(err.Error()))
	}
	status, err := s.statusAfterOAuth(ctx, conn)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.CompleteMCPServerOAuthResponse{Status: status}), nil
}

// statusAfterOAuth returns the status of a connection that was made just now. Its
// server can have moved, or be gone, since the user began to authorize it.
func (s *MCPServerServiceServer) statusAfterOAuth(ctx context.Context, conn *mcpoauthrepo.Connection) (*agentsv1.MCPOAuthConnectionStatus, error) {
	srv, err := s.repo.GetMCPServer(ctx, conn.WorkspaceID, conn.ServerID)
	if errors.Is(err, configrepo.ErrNotFound) {
		err = errors.Join(err, s.oauthService.Disconnect(ctx, conn.WorkspaceID, conn.ServerID))
	}
	if err != nil {
		return nil, toConnectError(err)
	}
	now, err := s.oauthService.Status(ctx, conn.WorkspaceID, srv)
	return oauthStatusFromConnection(conn.ServerID, now, err), nil
}

func (s *MCPServerServiceServer) GetMCPServerOAuthStatus(ctx context.Context, req *connect.Request[agentsv1.GetMCPServerOAuthStatusRequest]) (*connect.Response[agentsv1.GetMCPServerOAuthStatusResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Msg.GetServerId()) == "" {
		return nil, connectx.RequiredArgument("server_id")
	}
	srv, err := s.repo.GetMCPServer(ctx, wsID, req.Msg.GetServerId())
	if err != nil {
		return nil, toConnectError(err)
	}
	if s.oauthService == nil {
		return connect.NewResponse(&agentsv1.GetMCPServerOAuthStatusResponse{Status: disconnectedOAuthStatus(srv.GetId(), "mcp oauth service is not configured")}), nil
	}
	conn, err := s.oauthService.Status(ctx, wsID, srv)
	return connect.NewResponse(&agentsv1.GetMCPServerOAuthStatusResponse{Status: oauthStatusFromConnection(srv.GetId(), conn, err)}), nil
}

func (s *MCPServerServiceServer) DisconnectMCPServerOAuth(ctx context.Context, req *connect.Request[agentsv1.DisconnectMCPServerOAuthRequest]) (*connect.Response[agentsv1.DisconnectMCPServerOAuthResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Msg.GetServerId()) == "" {
		return nil, connectx.RequiredArgument("server_id")
	}
	if _, err := s.repo.GetMCPServer(ctx, wsID, req.Msg.GetServerId()); err != nil {
		return nil, toConnectError(err)
	}
	if s.oauthService != nil {
		if err := s.oauthService.Disconnect(ctx, wsID, req.Msg.GetServerId()); err != nil {
			return nil, connectx.InternalWith(err)
		}
	}
	return connect.NewResponse(&agentsv1.DisconnectMCPServerOAuthResponse{Status: disconnectedOAuthStatus(req.Msg.GetServerId(), "disconnected")}), nil
}

func (s *MCPServerServiceServer) CompleteMCPServerOAuthCallback(ctx context.Context, state, code string) (string, *agentsv1.MCPOAuthConnectionStatus, error) {
	if s.oauthService == nil {
		return "", nil, fmt.Errorf("mcp oauth service is not configured")
	}
	result, err := s.oauthService.CompleteByState(ctx, state, code)
	if err != nil {
		return "", nil, err
	}
	status, err := s.statusAfterOAuth(ctx, result.Connection)
	if err == nil && status.GetState() != agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_CONNECTED {
		err = errors.New(status.GetDetail())
	}
	return result.ReturnURL, status, err
}

func (s *MCPServerServiceServer) mcpHTTPClientFactory() internalagent.MCPHTTPClientFactory {
	return s.httpFactory
}

func oauthStatusFromConnection(serverID string, conn *mcpoauthrepo.Connection, err error) *agentsv1.MCPOAuthConnectionStatus {
	if err != nil {
		if errors.Is(err, mcpoauthrepo.ErrNotFound) {
			return disconnectedOAuthStatus(serverID, "")
		}
		return &agentsv1.MCPOAuthConnectionStatus{
			ServerId:  serverID,
			State:     agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_ERROR,
			Detail:    err.Error(),
			CheckedAt: timestamppb.New(time.Now().UTC()),
		}
	}
	if conn == nil {
		return disconnectedOAuthStatus(serverID, "")
	}
	status := &agentsv1.MCPOAuthConnectionStatus{
		ServerId:  conn.ServerID,
		State:     conn.State,
		Detail:    conn.LastError,
		Scopes:    append([]string(nil), conn.Scopes...),
		CheckedAt: timestamppb.New(time.Now().UTC()),
	}
	if !conn.ConnectedAt.IsZero() {
		status.ConnectedAt = timestamppb.New(conn.ConnectedAt)
	}
	if !conn.ExpiresAt.IsZero() {
		status.ExpiresAt = timestamppb.New(conn.ExpiresAt)
	}
	return status
}

func disconnectedOAuthStatus(serverID, detail string) *agentsv1.MCPOAuthConnectionStatus {
	return &agentsv1.MCPOAuthConnectionStatus{
		ServerId:  serverID,
		State:     agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_DISCONNECTED,
		Detail:    detail,
		CheckedAt: timestamppb.New(time.Now().UTC()),
	}
}

func (s *MCPServerServiceServer) reloadRuntime(ctx context.Context) error {
	if s.runtime == nil {
		return nil
	}
	if err := s.runtime.ReloadRunner(ctx); err != nil {
		return toConnectError(err)
	}
	return nil
}
