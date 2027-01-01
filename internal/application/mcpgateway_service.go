package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	gateway "go.orx.me/apps/butter/internal/mcpgateway"
	"go.orx.me/apps/butter/internal/repo/auth"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/repo/mcpgateway"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
)

const (
	mcpGatewayMaxNameLen = 100
	mcpGatewayMaxGrants  = 100
	mcpGatewayMaxTools   = 500

	mcpGatewayDefaultCallPage = 50
	mcpGatewayMaxCallPage     = 200
)

// mcpServerGetter is what the service needs of the config repository.
type mcpServerGetter interface {
	GetMCPServer(ctx context.Context, workspaceID, id string) (*agentsv1.MCPServer, error)
}

// MCPGatewayServiceServer manages the keys of the MCP Gateway and reads its call
// log. A key uses the workspace's own credentials at other services, so only
// owners and admins may change keys or read what was called; any member may list
// the keys.
type MCPGatewayServiceServer struct {
	keys    mcpgateway.KeyRepository
	calls   mcpgateway.CallRepository
	wsRepo  workspacerepo.Repository
	servers mcpServerGetter
}

var _ agentsv1connect.MCPGatewayServiceHandler = (*MCPGatewayServiceServer)(nil)

// NewMCPGatewayServiceServer returns a service whose calls fail until SetRepo.
func NewMCPGatewayServiceServer() *MCPGatewayServiceServer { return &MCPGatewayServiceServer{} }

// SetRepo attaches the repositories after bootstrap.
func (s *MCPGatewayServiceServer) SetRepo(keys mcpgateway.KeyRepository, calls mcpgateway.CallRepository) {
	s.keys, s.calls = keys, calls
}

// SetWorkspaceRepo wires workspace memberships for the owner/admin check.
func (s *MCPGatewayServiceServer) SetWorkspaceRepo(repo workspacerepo.Repository) { s.wsRepo = repo }

// SetMCPServers wires the MCP servers that keys can be given.
func (s *MCPGatewayServiceServer) SetMCPServers(servers mcpServerGetter) { s.servers = servers }

// workspace returns the workspace of the request once the store is attached.
func (s *MCPGatewayServiceServer) workspace(ctx context.Context) (string, error) {
	if s.keys == nil || s.calls == nil {
		return "", connect.NewError(connect.CodeFailedPrecondition, errors.New("mcp gateway store not available"))
	}
	return requireWorkspace(ctx)
}

// managedWorkspace is workspace for a caller who manages it.
func (s *MCPGatewayServiceServer) managedWorkspace(ctx context.Context) (string, error) {
	wsID, err := s.workspace(ctx)
	if err != nil {
		return "", err
	}
	return wsID, requireWorkspaceManageRole(ctx, s.wsRepo, wsID, "mcp_gateway")
}

func mcpGatewayKeyError(err error) error {
	if errors.Is(err, mcpgateway.ErrNotFound) {
		return connectx.NotFound(err.Error())
	}
	return connectx.InternalWith(err)
}

func (s *MCPGatewayServiceServer) ListMCPGatewayKeys(ctx context.Context, _ *connect.Request[agentsv1.ListMCPGatewayKeysRequest]) (*connect.Response[agentsv1.ListMCPGatewayKeysResponse], error) {
	wsID, err := s.workspace(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := s.keys.ListKeys(ctx, wsID)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.ListMCPGatewayKeysResponse{Keys: keys}), nil
}

func (s *MCPGatewayServiceServer) CreateMCPGatewayKey(ctx context.Context, req *connect.Request[agentsv1.CreateMCPGatewayKeyRequest]) (*connect.Response[agentsv1.CreateMCPGatewayKeyResponse], error) {
	wsID, err := s.managedWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	name := strings.TrimSpace(req.Msg.GetName())
	switch {
	case name == "":
		return nil, connectx.RequiredArgument("name")
	case utf8.RuneCountInString(name) > mcpGatewayMaxNameLen:
		return nil, connectx.InvalidArgument("name", fmt.Sprintf("must be at most %d characters", mcpGatewayMaxNameLen))
	case strings.ContainsFunc(name, unicode.IsControl):
		return nil, connectx.InvalidArgument("name", "must not contain control characters")
	}
	if expires := req.Msg.GetExpiresAt(); expires != nil && (!expires.IsValid() || !expires.AsTime().After(now)) {
		return nil, connectx.InvalidArgument("expires_at", "must be in the future")
	}
	if err := s.checkGrants(ctx, wsID, req.Msg.GetGrants()); err != nil {
		return nil, err
	}

	secret, err := generateMCPGatewaySecret()
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	key := &agentsv1.MCPGatewayKey{
		Id:          uuid.NewString(),
		WorkspaceId: wsID,
		Name:        name,
		Prefix:      tokenPrefix(secret),
		Grants:      req.Msg.GetGrants(),
		CreatedAt:   timestamppb.New(now),
		ExpiresAt:   req.Msg.GetExpiresAt(),
	}
	if user, ok := auth.UserFromContext(ctx); ok {
		key.CreatedBy = user.GetId()
	}
	logger := log.FromContext(ctx)
	if err := s.keys.CreateKey(ctx, key, HashAPITokenSecret(secret)); err != nil {
		logger.Error("create mcp gateway key failed", "workspace_id", wsID, "name", name, "err", err)
		return nil, connectx.InternalWith(err)
	}
	if err := s.dropDeletedServers(ctx, key); err != nil {
		return nil, err
	}
	logger.Info("mcp gateway key created", "workspace_id", wsID, "id", key.GetId(), "name", name, "created_by", key.GetCreatedBy())
	return connect.NewResponse(&agentsv1.CreateMCPGatewayKeyResponse{Key: key, Secret: secret}), nil
}

func (s *MCPGatewayServiceServer) UpdateMCPGatewayKey(ctx context.Context, req *connect.Request[agentsv1.UpdateMCPGatewayKeyRequest]) (*connect.Response[agentsv1.UpdateMCPGatewayKeyResponse], error) {
	wsID, err := s.managedWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetId() == "" {
		return nil, connectx.RequiredArgument("id")
	}
	if err := s.checkGrants(ctx, wsID, req.Msg.GetGrants()); err != nil {
		return nil, err
	}
	key, err := s.keys.SetGrants(ctx, wsID, req.Msg.GetId(), req.Msg.GetGrants())
	if err != nil {
		return nil, mcpGatewayKeyError(err)
	}
	if err := s.dropDeletedServers(ctx, key); err != nil {
		return nil, err
	}
	log.FromContext(ctx).Info("mcp gateway key updated", "workspace_id", wsID, "id", key.GetId(), "name", key.GetName(), "servers", len(key.GetGrants()))
	return connect.NewResponse(&agentsv1.UpdateMCPGatewayKeyResponse{Key: key}), nil
}

func (s *MCPGatewayServiceServer) RevokeMCPGatewayKey(ctx context.Context, req *connect.Request[agentsv1.RevokeMCPGatewayKeyRequest]) (*connect.Response[agentsv1.RevokeMCPGatewayKeyResponse], error) {
	wsID, err := s.managedWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetId() == "" {
		return nil, connectx.RequiredArgument("id")
	}
	key, err := s.keys.RevokeKey(ctx, wsID, req.Msg.GetId())
	if err != nil {
		return nil, mcpGatewayKeyError(err)
	}
	log.FromContext(ctx).Info("mcp gateway key revoked", "workspace_id", wsID, "id", key.GetId(), "name", key.GetName())
	return connect.NewResponse(&agentsv1.RevokeMCPGatewayKeyResponse{Key: key}), nil
}

func (s *MCPGatewayServiceServer) ListMCPGatewayCalls(ctx context.Context, req *connect.Request[agentsv1.ListMCPGatewayCallsRequest]) (*connect.Response[agentsv1.ListMCPGatewayCallsResponse], error) {
	wsID, err := s.managedWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	filter := mcpgateway.CallFilter{
		KeyID: req.Msg.GetKeyId(), ServerID: req.Msg.GetServerId(), Tool: req.Msg.GetTool(), Result: req.Msg.GetResult(),
	}
	if from := req.Msg.GetFrom(); from != nil {
		if !from.IsValid() {
			return nil, connectx.InvalidArgument("from", "is not a valid time")
		}
		filter.From = from.AsTime()
	}
	if to := req.Msg.GetTo(); to != nil {
		if !to.IsValid() {
			return nil, connectx.InvalidArgument("to", "is not a valid time")
		}
		filter.To = to.AsTime()
	}
	size := int(req.Msg.GetPageSize())
	if size <= 0 {
		size = mcpGatewayDefaultCallPage
	}
	calls, next, err := s.calls.ListCalls(ctx, wsID, filter, min(size, mcpGatewayMaxCallPage), req.Msg.GetPageToken(), time.Now())
	if errors.Is(err, mcpgateway.ErrInvalidPageToken) {
		return nil, connectx.InvalidArgument("page_token", "is not valid")
	}
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.ListMCPGatewayCallsResponse{Calls: calls, NextPageToken: next}), nil
}

// checkGrants validates what a key is to be given. A grant of no tools is fine:
// it grants nothing.
func (s *MCPGatewayServiceServer) checkGrants(ctx context.Context, wsID string, grants []*agentsv1.MCPGatewayGrant) error {
	if len(grants) > mcpGatewayMaxGrants {
		return connectx.InvalidArgument("grants", fmt.Sprintf("must name at most %d servers", mcpGatewayMaxGrants))
	}
	servers := map[string]bool{}
	for _, grant := range grants {
		id := grant.GetServerId()
		switch {
		case id == "":
			return connectx.RequiredArgument("grants.server_id")
		case strings.ContainsFunc(id, unicode.IsControl):
			return connectx.InvalidArgument("grants.server_id", "must not contain control characters")
		case servers[id]:
			return connectx.InvalidArgument("grants", fmt.Sprintf("name server %q twice", id))
		case grant.GetAllTools() && len(grant.GetTools()) > 0:
			return connectx.InvalidArgument("grants", fmt.Sprintf("set both all_tools and tools for server %q", id))
		case len(grant.GetTools()) > mcpGatewayMaxTools:
			return connectx.InvalidArgument("grants.tools", fmt.Sprintf("must name at most %d tools of server %q", mcpGatewayMaxTools, id))
		}
		servers[id] = true
		tools := map[string]bool{}
		for _, tool := range grant.GetTools() {
			switch {
			case tool == "":
				return connectx.InvalidArgument("grants.tools", fmt.Sprintf("hold an empty name for server %q", id))
			case strings.ContainsFunc(tool, unicode.IsControl):
				return connectx.InvalidArgument("grants.tools", fmt.Sprintf("must not contain control characters: %q of server %q", tool, id))
			case tools[tool]:
				return connectx.InvalidArgument("grants.tools", fmt.Sprintf("name %q of server %q twice", tool, id))
			}
			tools[tool] = true
		}
	}
	missing, err := s.missingServers(ctx, wsID, grants)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return connectx.InvalidArgument("grants.server_id", fmt.Sprintf("%q is not an MCP server of this workspace", missing[0]))
	}
	return nil
}

// missingServers returns the granted servers that the workspace does not have.
func (s *MCPGatewayServiceServer) missingServers(ctx context.Context, wsID string, grants []*agentsv1.MCPGatewayGrant) ([]string, error) {
	if len(grants) > 0 && s.servers == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("mcp server repository not configured"))
	}
	var missing []string
	for _, grant := range grants {
		_, err := s.servers.GetMCPServer(ctx, wsID, grant.GetServerId())
		if errors.Is(err, configrepo.ErrNotFound) {
			missing = append(missing, grant.GetServerId())
		} else if err != nil {
			return nil, connectx.InternalWith(err)
		}
	}
	return missing, nil
}

// dropDeletedServers takes servers out of a key just saved that were deleted
// since checkGrants. Their deletion may have gone through the keys before this
// one was saved, and a later server with the same ID would inherit the access.
func (s *MCPGatewayServiceServer) dropDeletedServers(ctx context.Context, key *agentsv1.MCPGatewayKey) error {
	missing, err := s.missingServers(ctx, key.GetWorkspaceId(), key.GetGrants())
	if err != nil {
		return err
	}
	for _, id := range missing {
		if err := s.keys.RemoveServer(ctx, key.GetWorkspaceId(), id); err != nil {
			return connectx.InternalWith(err)
		}
	}
	// A copy, as a new key shares its grants with the request.
	key.Grants = slices.DeleteFunc(slices.Clone(key.Grants), func(g *agentsv1.MCPGatewayGrant) bool { return slices.Contains(missing, g.GetServerId()) })
	return nil
}

func generateMCPGatewaySecret() (string, error) {
	buf := make([]byte, tokenSecretLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return gateway.KeyPrefix + hex.EncodeToString(buf), nil
}
