package http

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/gin-gonic/gin"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/workspace"
	wsctx "go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// unauthenticatedFallbackWarn ensures the loud "no auth wired" warning is
// emitted at most once per process; gating it lets us keep the message
// visible without spamming the logs on every request.
var unauthenticatedFallbackWarn sync.Once

// WorkspaceRepoProvider returns the active workspace repository, if wired.
type WorkspaceRepoProvider func() workspace.Repository

const (
	bearerPrefix        = "Bearer "
	defaultTouchTimeout = 2 * time.Second
)

type APITokenRepoProvider func() apitoken.Repository

type AuthRepoProvider func() auth.Repository

// AuthMiddleware validates incoming requests against the stored user
// sessions. The legacy root API token and API-token repo are still accepted for
// integrations/migration, but dashboard login should use AuthService.Login.
//
// On success the middleware also resolves the workspace requested via
// X-Workspace-ID (or falls back to the API token's own workspace) and
// validates that the caller is a member. The resolved workspace id is then
// attached to the request context so ConnectRPC services can scope their reads
// and writes.
func AuthMiddleware(cfg *config.AppConfig, authProvider AuthRepoProvider, apiTokenProvider APITokenRepoProvider, workspaceProvider WorkspaceRepoProvider) gin.HandlerFunc {
	rootToken := strings.TrimSpace(cfg.APIToken)
	allowUnauthenticated := cfg.Auth.AllowUnauthenticated

	return func(c *gin.Context) {
		// The MCP Gateway checks its own keys. The route is compared, not the path,
		// so that nothing beside it is let through. Without CORS headers, other
		// websites cannot read its answers.
		if c.FullPath() == mcpGatewayPath {
			c.Next()
			return
		}
		applyCORSHeaders(c)
		// CORS preflight: Connect-Web clients issue OPTIONS before the
		// actual RPC POST. Preflight carries no credentials, so answer it
		// before auth; the actual request is still authenticated below.
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		if isPublicPath(c.Request.URL.Path) {
			c.Next()
			return
		}

		var authRepo auth.Repository
		if authProvider != nil {
			authRepo = authProvider()
		}
		var apiTokenRepo apitoken.Repository
		if apiTokenProvider != nil {
			apiTokenRepo = apiTokenProvider()
		}
		var workspaceRepo workspace.Repository
		if workspaceProvider != nil {
			workspaceRepo = workspaceProvider()
		}

		// Dev/legacy bootstrap path. Without any auth wiring we previously
		// granted admin to every request; that silently opens the dashboard
		// when a production deployment misconfigures auth, so the path is
		// now opt-in via auth.allow_unauthenticated.
		if rootToken == "" && authRepo == nil && apiTokenRepo == nil {
			if !allowUnauthenticated {
				log.FromContext(c.Request.Context()).Warn(
					"auth not configured and allow_unauthenticated=false; rejecting request",
					"path", c.Request.URL.Path,
				)
				unauthorized(c)
				return
			}
			unauthenticatedFallbackWarn.Do(func() {
				log.FromContext(c.Request.Context()).Warn(
					"AUTH DISABLED: auth.allow_unauthenticated is true and no auth is wired; every request is granted admin. Do not run this configuration in production.",
				)
			})
			ctx := auth.WithAdmin(c.Request.Context())
			ctx, ok := applyWorkspaceHeader(ctx, c, workspaceRepo, "", true)
			if !ok {
				forbiddenWorkspace(c)
				return
			}
			c.Request = c.Request.WithContext(ctx)
			c.Next()
			return
		}

		token, ok := bearerToken(c)
		if !ok {
			unauthorized(c)
			return
		}

		if authRepo != nil {
			session, user, err := authRepo.LookupSession(c.Request.Context(), hashSecret(token), time.Now().UTC())
			if err == nil {
				go touchSession(authRepo, session.ID)
				ctx := auth.WithAuthenticated(c.Request.Context(), user, session)
				if user.GetRole() == "admin" {
					ctx = auth.WithAdmin(ctx)
				}
				ctx, wsOK := applyWorkspaceHeader(ctx, c, workspaceRepo, user.GetId(), user.GetRole() == "admin")
				if !wsOK {
					forbiddenWorkspace(c)
					return
				}
				c.Request = c.Request.WithContext(ctx)
				c.Next()
				return
			}
			if !errors.Is(err, auth.ErrSessionNotFound) && !errors.Is(err, auth.ErrUserNotFound) && !errors.Is(err, auth.ErrUserDisabled) {
				log.FromContext(c.Request.Context()).Warn("auth session lookup failed", "err", err)
			}
		}

		// Try root token (constant-time compare) for ops/daemon/API compatibility.
		if rootToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(rootToken)) == 1 {
			ctx := auth.WithAdmin(c.Request.Context())
			ctx, wsOK := applyWorkspaceHeader(ctx, c, workspaceRepo, "", true)
			if !wsOK {
				forbiddenWorkspace(c)
				return
			}
			c.Request = c.Request.WithContext(ctx)
			c.Next()
			return
		}

		if apiTokenRepo != nil {
			stored, err := apiTokenRepo.Lookup(c.Request.Context(), hashSecret(token))
			if err == nil {
				if stored.GetKind() == agentsv1.APITokenKind_API_TOKEN_KIND_DAEMON {
					log.FromContext(c.Request.Context()).Warn(
						"daemon token attempted HTTP API access; rejecting",
						"token_id", stored.GetId(),
					)
					unauthorized(c)
					return
				}
				automationEditor := slices.Contains(stored.GetScopes(), apitoken.MCPAutomationWriteScope)
				agentEditor := slices.Contains(stored.GetScopes(), apitoken.MCPAgentWriteScope)
				allowedScope := hasAPIScope(stored.GetScopes())
				if automationEditor || agentEditor {
					allowedScope = c.FullPath() == workspaceMCPPath
				}
				if stored.GetKind() != agentsv1.APITokenKind_API_TOKEN_KIND_USER || !allowedScope {
					log.FromContext(c.Request.Context()).Warn(
						"api token lacks HTTP API scope; rejecting",
						"token_id", stored.GetId(),
					)
					unauthorized(c)
					return
				}
				if expires := stored.GetExpiresAt(); expires != nil && time.Now().UTC().After(expires.AsTime()) {
					log.FromContext(c.Request.Context()).Warn(
						"expired api token rejected",
						"token_id", stored.GetId(),
					)
					unauthorized(c)
					return
				}
				// API tokens are workspace-scoped by design. A stored token
				// without a workspace_id signals data corruption or a
				// creation-time bug; previously such a token would silently
				// fall back to applyWorkspaceHeader with admin=true and let
				// the caller pick any workspace via the header. Reject it
				// instead so the invariant is enforced defensively.
				if strings.TrimSpace(stored.GetWorkspaceId()) == "" {
					log.FromContext(c.Request.Context()).Warn(
						"api token has no workspace binding; rejecting",
						"token_id", stored.GetId(),
					)
					unauthorized(c)
					return
				}
				go touchAPIToken(apiTokenRepo, stored.GetId())
				ctx := wsctx.WithID(c.Request.Context(), stored.GetWorkspaceId())
				ctx = auth.WithAPIToken(ctx, stored.GetId())
				if automationEditor {
					ctx = auth.WithMCPAutomationEditor(ctx)
				}
				if agentEditor {
					ctx = auth.WithMCPAgentEditor(ctx)
				}
				c.Request = c.Request.WithContext(ctx)
				c.Next()
				return
			}
			if !errors.Is(err, apitoken.ErrNotFound) {
				log.FromContext(c.Request.Context()).Warn("api token lookup failed", "err", err)
			}
		}

		unauthorized(c)
	}
}

func hasAPIScope(scopes []string) bool {
	for _, scope := range scopes {
		if scope == "api:*" {
			return true
		}
	}
	return false
}

func applyCORSHeaders(c *gin.Context) {
	origin := c.GetHeader("Origin")
	if origin == "" {
		return
	}
	header := c.Writer.Header()
	header.Set("Access-Control-Allow-Origin", origin)
	header.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	header.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Workspace-ID, Connect-Protocol-Version")
	header.Set("Access-Control-Expose-Headers", "Content-Type, Connect-Error-Code, Connect-Error-Message")
}

// applyWorkspaceHeader resolves the X-Workspace-ID header (if set) and
// validates that the authenticated user is a member of that workspace.
// Returns a context with the workspace id attached and ok=true, the original
// context with ok=true when no header is present (the workspace remains
// implicit until a downstream service requires it), or ok=false when the
// header names an unknown workspace or one the user is not a member of —
// callers must reject the request rather than silently dropping the header.
func applyWorkspaceHeader(ctx context.Context, c *gin.Context, repo workspace.Repository, userID string, isAdmin bool) (context.Context, bool) {
	header := strings.TrimSpace(c.GetHeader(wsctx.HeaderName))
	if header == "" {
		return ctx, true
	}
	if repo == nil {
		// No repo wired yet: accept the header verbatim. This keeps
		// development/test setups working before bootstrap completes.
		return wsctx.WithID(ctx, header), true
	}
	ws, err := repo.GetWorkspace(ctx, header)
	if err != nil {
		log.FromContext(ctx).Warn("workspace header rejected", "workspace_id", header, "err", err)
		return ctx, false
	}
	if !isAdmin && userID != "" {
		member, err := repo.IsMember(ctx, ws.GetId(), userID)
		if err != nil {
			log.FromContext(ctx).Warn("workspace membership check failed", "workspace_id", ws.GetId(), "user_id", userID, "err", err)
			return ctx, false
		}
		if !member {
			log.FromContext(ctx).Warn("workspace access denied", "workspace_id", ws.GetId(), "user_id", userID)
			return ctx, false
		}
	}
	return wsctx.WithID(ctx, ws.GetId()), true
}

// forbiddenWorkspace rejects a request whose X-Workspace-ID header failed
// validation (unknown workspace, membership denied, or lookup error).
func forbiddenWorkspace(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "workspace access denied"})
}

// APITokenAuthMiddleware is kept for tests/backward compatibility.
func APITokenAuthMiddleware(cfg *config.AppConfig, provider APITokenRepoProvider) gin.HandlerFunc {
	return AuthMiddleware(cfg, nil, provider, nil)
}

func isPublicPath(path string) bool {
	switch path {
	case "/ping",
		"/api/agents.v1.AuthService/Login",
		"/api/agents.v1.AuthService/ListOAuthProviders",
		"/api/agents.v1.AuthService/BeginOAuthFlow",
		"/api/agents.v1.AuthService/CompleteOAuthFlow",
		"/api/agents.v1.AuthService/RedeemOAuthHandoff",
		"/api/agents.v1.DaemonConnectorService/Connect",
		"/api/agents.v1.DaemonConnectorService/Register",
		"/api/agents.v1.DaemonConnectorService/Poll",
		"/api/agents.v1.DaemonConnectorService/ReportTaskUpdate",
		"/api/agents.v1.DaemonConnectorService/Unregister",
		"/api/mcp/oauth/callback",
		// The browser returns from Linear without a Butter session; the
		// single-use install state authenticates the callback.
		LinearOAuthCallbackPath,
		PlaneOAuthCallbackPath:
		return true
	}
	// The Telegram callback carries a Channel ID in the path and
	// authenticates with the per-Channel secret Telegram echoes, not with a
	// Butter session or workspace header.
	// The Linear webhook likewise carries an App ID and authenticates with
	// Linear's HMAC signature over the body.
	// The repository webhook carries a workspace ID and authenticates with the
	// secret of that workspace's repository binding.
	return strings.HasPrefix(path, "/api/telegram/webhook/") || strings.HasPrefix(path, linearWebhookPrefix) || strings.HasPrefix(path, "/api/plane/webhook/") || strings.HasPrefix(path, repositoryWebhookPrefix)
}

func bearerToken(c *gin.Context) (string, bool) {
	authHeader := c.GetHeader("Authorization")
	if !strings.HasPrefix(authHeader, bearerPrefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(authHeader, bearerPrefix))
	return token, token != ""
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func touchAPIToken(repo apitoken.Repository, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultTouchTimeout)
	defer cancel()
	_ = repo.TouchLastUsed(ctx, id)
}

func touchSession(repo auth.Repository, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultTouchTimeout)
	defer cancel()
	_ = repo.TouchSession(ctx, id, time.Now().UTC())
}

func unauthorized(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
}
