package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/apitoken"
	"go.orx.me/apps/butter/internal/repo/auth"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// tokenSecretLen is the number of random bytes used in each token (excluding
// the "bt_" prefix). 24 bytes → 48 hex chars → 51 char full secret.
const tokenSecretLen = 24

// tokenPrefixLen is the visible portion of the secret stored as `prefix`.
const tokenPrefixLen = 12

// APITokenServiceServer manages API bearer tokens. A token acts for its
// whole workspace (it reaches every session there), so only workspace owners
// and admins may mint or revoke one; any member may list them.
type APITokenServiceServer struct {
	repo   apitoken.Repository
	wsRepo workspacerepo.Repository
}

func NewAPITokenServiceServer(repo apitoken.Repository) *APITokenServiceServer {
	return &APITokenServiceServer{repo: repo}
}

// SetRepo swaps the underlying repository. Used to attach the persistent
// backend after bootstrap.
func (s *APITokenServiceServer) SetRepo(repo apitoken.Repository) {
	s.repo = repo
}

// SetWorkspaceRepo wires workspace memberships for the owner/admin check.
func (s *APITokenServiceServer) SetWorkspaceRepo(repo workspacerepo.Repository) {
	s.wsRepo = repo
}

func (s *APITokenServiceServer) ListAPITokens(ctx context.Context, _ *connect.Request[agentsv1.ListAPITokensRequest]) (*connect.Response[agentsv1.ListAPITokensResponse], error) {
	if s.repo == nil {
		return connect.NewResponse(&agentsv1.ListAPITokensResponse{}), nil
	}
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	tokens, err := s.repo.List(ctx, wsID)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.ListAPITokensResponse{Tokens: tokens}), nil
}

func (s *APITokenServiceServer) CreateAPIToken(ctx context.Context, req *connect.Request[agentsv1.CreateAPITokenRequest]) (*connect.Response[agentsv1.CreateAPITokenResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("api token store not available"))
	}
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	var scopes []string
	if req.Msg.GetMcpAutomationEditor() {
		scopes = append(scopes, apitoken.MCPAutomationWriteScope)
	}
	if req.Msg.GetMcpAgentEditor() {
		scopes = append(scopes, apitoken.MCPAgentWriteScope)
	}
	if len(scopes) > 0 {
		if _, ok := auth.UserFromContext(ctx); !ok {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to create an MCP editor token"))
		}
		if err := requireWorkspaceRole(ctx, s.wsRepo, wsID, "owner"); err != nil {
			return nil, err
		}
	} else {
		if err := requireWorkspaceManageRole(ctx, s.wsRepo, wsID, "api_token"); err != nil {
			return nil, err
		}
		scopes = []string{"api:*"}
	}
	name := req.Msg.GetName()
	if name == "" {
		return nil, connectx.RequiredArgument("name")
	}

	secret, err := generateSecret()
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	hash := HashAPITokenSecret(secret)

	token := &agentsv1.APIToken{
		Id:          uuid.NewString(),
		Name:        name,
		Prefix:      tokenPrefix(secret),
		CreatedAt:   timestamppb.New(time.Now().UTC()),
		WorkspaceId: wsID,
		Kind:        agentsv1.APITokenKind_API_TOKEN_KIND_USER,
		Scopes:      scopes,
	}
	logger := log.FromContext(ctx)
	if err := s.repo.Create(ctx, token, hash); err != nil {
		logger.Error("create api token failed", "workspace_id", wsID, "name", name, "err", err)
		return nil, connectx.InternalWith(err)
	}
	logger.Info("api token created", "workspace_id", wsID, "id", token.GetId(), "name", name, "prefix", token.GetPrefix())
	return connect.NewResponse(&agentsv1.CreateAPITokenResponse{Token: token, Secret: secret}), nil
}

func (s *APITokenServiceServer) RevokeAPIToken(ctx context.Context, req *connect.Request[agentsv1.RevokeAPITokenRequest]) (*connect.Response[agentsv1.RevokeAPITokenResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("api token store not available"))
	}
	if req.Msg.GetId() == "" {
		return nil, connectx.RequiredArgument("id")
	}
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireWorkspaceManageRole(ctx, s.wsRepo, wsID, "api_token"); err != nil {
		return nil, err
	}
	existing, err := s.repo.Get(ctx, req.Msg.GetId())
	if err != nil {
		if errors.Is(err, apitoken.ErrNotFound) {
			return nil, connectx.NotFound("api token not found")
		}
		return nil, connectx.InternalWith(err)
	}
	// Disguise cross-tenant revoke attempts as NotFound to avoid leaking the
	// existence of tokens belonging to other workspaces.
	if existing.GetWorkspaceId() != wsID {
		return nil, connectx.NotFound("api token not found")
	}
	logger := log.FromContext(ctx)
	token, err := s.repo.Revoke(ctx, req.Msg.GetId())
	if err != nil {
		if errors.Is(err, apitoken.ErrNotFound) {
			return nil, connectx.NotFound("api token not found")
		}
		logger.Error("revoke api token failed", "workspace_id", wsID, "id", req.Msg.GetId(), "err", err)
		return nil, connectx.InternalWith(err)
	}
	logger.Info("api token revoked", "workspace_id", wsID, "id", token.GetId(), "name", token.GetName())
	return connect.NewResponse(&agentsv1.RevokeAPITokenResponse{Token: token}), nil
}

// HashAPITokenSecret is shared between the service and the auth middleware so
// they agree on the hash function for stored tokens.
func HashAPITokenSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func generateSecret() (string, error) {
	buf := make([]byte, tokenSecretLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "bt_" + hex.EncodeToString(buf), nil
}

func tokenPrefix(secret string) string {
	if len(secret) <= tokenPrefixLen {
		return secret
	}
	return secret[:tokenPrefixLen]
}
