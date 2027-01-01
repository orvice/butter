package mcpoauth

import (
	"context"
	"errors"
	"time"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

var (
	ErrNotFound = errors.New("mcp oauth connection not found")
	// ErrChanged means the stored token is not the expected one any more: it
	// was refreshed, the user connected again, or the connection is gone.
	ErrChanged = errors.New("mcp oauth connection changed")
)

// Connection stores the server-side OAuth state for one workspace-scoped MCP
// server. Secret fields are encrypted before they reach repository storage.
type Connection struct {
	WorkspaceID string
	ServerID    string
	// ServerAddress is where the server was when the user authorized it (see
	// netguard.Address). The token is for that address only.
	ServerAddress           string
	UserID                  string
	State                   agentsv1.MCPOAuthConnectionState
	ClientID                string
	EncryptedClientSecret   string
	AuthorizationURL        string
	TokenURL                string
	Resource                string
	Scopes                  []string
	EncryptedToken          string
	ConnectedAt             time.Time
	ExpiresAt               time.Time
	LastCheckedAt           time.Time
	LastError               string
	ReauthorizationRequired bool
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// Clone returns a detached copy safe for callers to mutate.
func (c *Connection) Clone() *Connection {
	if c == nil {
		return nil
	}
	out := *c
	if c.Scopes != nil {
		out.Scopes = append([]string(nil), c.Scopes...)
	}
	return &out
}

// Repository persists OAuth connection records keyed by workspace and MCP
// server id.
type Repository interface {
	Get(ctx context.Context, workspaceID, serverID string) (*Connection, error)
	// Save creates the connection or replaces it, whatever is stored.
	Save(ctx context.Context, conn *Connection) error
	// Replace stores conn, a changed result of Get, if the stored token is
	// still encryptedToken, and returns ErrChanged otherwise. Encrypting a
	// token twice gives different texts, so equal ones are the same write.
	Replace(ctx context.Context, conn *Connection, encryptedToken string) error
	Delete(ctx context.Context, workspaceID, serverID string) error
}
