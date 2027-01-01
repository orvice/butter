// Package mcpgateway stores the keys of the MCP Gateway and the records of what
// was called with them.
package mcpgateway

import (
	"context"
	"errors"
	"time"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// ErrNotFound is returned for a key that does not exist, or not in the
// workspace asked for.
var ErrNotFound = errors.New("mcp gateway key not found")

// ErrInvalidPageToken is returned for a page token that ListCalls did not make.
var ErrInvalidPageToken = errors.New("invalid page token")

// KeyRepository persists gateway keys. Secrets are stored hashed.
type KeyRepository interface {
	// ListKeys returns a workspace's keys, newest first, revoked and expired ones
	// included.
	ListKeys(ctx context.Context, workspaceID string) ([]*agentsv1.MCPGatewayKey, error)
	// CreateKey fails when the ID or the hash is taken.
	CreateKey(ctx context.Context, key *agentsv1.MCPGatewayKey, secretHash string) error
	// SetGrants replaces what a key may use. A revoked key is not found.
	SetGrants(ctx context.Context, workspaceID, id string, grants []*agentsv1.MCPGatewayGrant) (*agentsv1.MCPGatewayKey, error)
	// RevokeKey revokes a key for good. Revoking it again changes nothing.
	RevokeKey(ctx context.Context, workspaceID, id string) (*agentsv1.MCPGatewayKey, error)
	// LookupKey returns the key with this secret hash, unless it is revoked or had
	// expired at now.
	LookupKey(ctx context.Context, secretHash string, now time.Time) (*agentsv1.MCPGatewayKey, error)
	// TouchKey records a use of the key at now, unless one within the last minute
	// is on record.
	TouchKey(ctx context.Context, id string, now time.Time) error
	// RemoveServer takes a server out of every key of the workspace, so that a
	// later server with the same ID does not inherit access.
	RemoveServer(ctx context.Context, workspaceID, serverID string) error
}

// Repository is what a storage backend provides.
type Repository interface {
	KeyRepository
	CallRepository
}

// CallFilter narrows ListCalls. Empty fields match everything.
type CallFilter struct {
	KeyID    string
	ServerID string
	Tool     string
	Result   agentsv1.MCPGatewayCallResult
	From     time.Time // started at or after
	To       time.Time // started before
}

// CallRepository persists the call records.
type CallRepository interface {
	// RecordCall stores a finished call.
	RecordCall(ctx context.Context, call *agentsv1.MCPGatewayCall) error
	// ListCalls returns a workspace's calls, newest first, without those that had
	// expired at now. Calls recorded between two pages neither repeat nor hide
	// others.
	ListCalls(ctx context.Context, workspaceID string, filter CallFilter, pageSize int, pageToken string, now time.Time) (calls []*agentsv1.MCPGatewayCall, next string, err error)
}
