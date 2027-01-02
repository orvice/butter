package auth

import (
	"context"
	"errors"
	"time"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

var (
	ErrUserNotFound      = errors.New("user not found")
	ErrUserAlreadyExists = errors.New("user already exists")
	ErrSessionNotFound   = errors.New("auth session not found")
	ErrUserDisabled      = errors.New("user disabled")
)

type Session struct {
	ID         string
	UserID     string
	TokenHash  string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastUsedAt time.Time
	Revoked    bool
}

// Repository is users plus their dashboard sign-in sessions. The two are
// stored apart: users in the storage backend, sessions always in Redis.
type Repository interface {
	UserRepository
	SessionRepository
}

// UserRepository stores dashboard users.
type UserRepository interface {
	CountUsers(ctx context.Context) (int64, error)
	// ListUsers returns every user, oldest first.
	ListUsers(ctx context.Context) ([]*agentsv1.User, error)
	// CreateUser returns ErrUserAlreadyExists when the ID, the username or the
	// (provider, external ID) pair is taken.
	CreateUser(ctx context.Context, user *agentsv1.User, passwordHash string) error
	UpdateUserPassword(ctx context.Context, id string, passwordHash string, updatedAt time.Time) (*agentsv1.User, error)
	// UpdateUserProfile updates the user's display name and (optionally)
	// avatar URL. If avatarURL is nil the stored avatar is left untouched;
	// pass a pointer to an empty string to clear it.
	UpdateUserProfile(ctx context.Context, id string, displayName string, avatarURL *string, updatedAt time.Time) (*agentsv1.User, error)
	SetUserDisabled(ctx context.Context, id string, disabled bool, updatedAt time.Time) (*agentsv1.User, error)
	FindUserByUsername(ctx context.Context, username string) (*agentsv1.User, string, error)
	FindUserByID(ctx context.Context, id string) (*agentsv1.User, string, error)
	// FindUserByExternalID looks up a user previously created via OAuth by
	// (provider, externalID). Returns ErrUserNotFound when the pair is unknown.
	FindUserByExternalID(ctx context.Context, provider, externalID string) (*agentsv1.User, error)
	GetUser(ctx context.Context, id string) (*agentsv1.User, error)
	// GetUsers returns the users with these IDs, in any order. An unknown ID is
	// left out.
	GetUsers(ctx context.Context, ids []string) ([]*agentsv1.User, error)
}

// SessionRepository stores dashboard sign-in sessions.
type SessionRepository interface {
	CreateSession(ctx context.Context, session *Session) error
	LookupSession(ctx context.Context, tokenHash string, now time.Time) (*Session, *agentsv1.User, error)
	TouchSession(ctx context.Context, id string, at time.Time) error
	RevokeSession(ctx context.Context, id string) error
}

type contextKey string

const (
	userContextKey                contextKey = "auth_user"
	sessionContextKey             contextKey = "auth_session"
	adminContextKey               contextKey = "auth_admin"
	apiTokenContextKey            contextKey = "auth_api_token"
	mcpAutomationEditorContextKey contextKey = "auth_mcp_automation_editor"
	mcpAgentEditorContextKey      contextKey = "auth_mcp_agent_editor"
)

// WithAPIToken tags a context authenticated by a workspace API token. Such a
// caller has no user: it acts for its token's workspace as a whole.
func WithAPIToken(ctx context.Context, tokenID string) context.Context {
	return context.WithValue(ctx, apiTokenContextKey, tokenID)
}

// APITokenFromContext returns the ID of the API token that authenticated the
// request, if one did.
func APITokenFromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(apiTokenContextKey).(string)
	return id, ok && id != ""
}

// WithMCPAutomationEditor marks a request authenticated with a dedicated MCP
// token that may write automations.
func WithMCPAutomationEditor(ctx context.Context) context.Context {
	return context.WithValue(ctx, mcpAutomationEditorContextKey, true)
}

func IsMCPAutomationEditor(ctx context.Context) bool {
	allowed, _ := ctx.Value(mcpAutomationEditorContextKey).(bool)
	return allowed
}

// WithMCPAgentEditor marks a request authenticated with a dedicated MCP token
// that may update agents.
func WithMCPAgentEditor(ctx context.Context) context.Context {
	return context.WithValue(ctx, mcpAgentEditorContextKey, true)
}

func IsMCPAgentEditor(ctx context.Context) bool {
	allowed, _ := ctx.Value(mcpAgentEditorContextKey).(bool)
	return allowed
}

func WithAuthenticated(ctx context.Context, user *agentsv1.User, session *Session) context.Context {
	ctx = context.WithValue(ctx, userContextKey, user)
	ctx = context.WithValue(ctx, sessionContextKey, session)
	return ctx
}

func UserFromContext(ctx context.Context) (*agentsv1.User, bool) {
	user, ok := ctx.Value(userContextKey).(*agentsv1.User)
	return user, ok && user != nil
}

func SessionFromContext(ctx context.Context) (*Session, bool) {
	session, ok := ctx.Value(sessionContextKey).(*Session)
	return session, ok && session != nil
}

// WithAdmin tags a context as belonging to an admin-equivalent caller: a
// session user with role "admin", a request authenticated via the root API
// token, or the dev/legacy bootstrap path. Services that expose
// cross-workspace data (notably the dashboard) check IsAdmin to scope access.
func WithAdmin(ctx context.Context) context.Context {
	return context.WithValue(ctx, adminContextKey, true)
}

// IsAdmin reports whether the context was tagged by WithAdmin, or whether the
// authenticated user carries role "admin".
func IsAdmin(ctx context.Context) bool {
	if flag, ok := ctx.Value(adminContextKey).(bool); ok && flag {
		return true
	}
	if user, ok := UserFromContext(ctx); ok && user.GetRole() == "admin" {
		return true
	}
	return false
}
