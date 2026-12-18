// Package bark stores workspace-scoped Bark Destinations (KON-275): reusable
// Bark push endpoints that Notify Groups reference by ID.
//
// The device key never enters the public model. Like Telegram Bot Tokens
// (issue #264) and ButterBox tokens (ADR-0011) it is stored as ciphertext in
// dedicated credential columns beside the resource: callers pass pre-encrypted
// ciphertext in and get ciphertext out, so implementations never see
// plaintext, and reads only derive `credential_state` /
// `credential_updated_at`.
package bark

import (
	"context"
	"errors"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

var (
	// ErrNotFound means no such Destination exists in the workspace.
	ErrNotFound = errors.New("not found")
	// ErrKeyExists means the workspace already has a Destination with that key.
	ErrKeyExists = errors.New("key already exists")
	// ErrNoCredential means the Destination exists but stores no device key.
	ErrNoCredential = errors.New("no credential")
)

// Credential is an encrypted device key as produced by the secretbox keyring,
// plus the master key ID that sealed it.
type Credential struct {
	Ciphertext string
	KeyID      string
}

// Set reports whether the credential holds a device key.
func (c Credential) Set() bool { return c.Ciphertext != "" }

// Repository stores Bark Destinations scoped to one workspace per call. IDs are
// caller-assigned UUIDs; keys are unique within a workspace, enforced by index
// rather than read-then-write. The derived fields `credential_state`,
// `credential_updated_at` and `workspace_id` are stamped on every read and
// ignored on writes.
type Repository interface {
	EnsureIndexes(ctx context.Context) error

	List(ctx context.Context, workspaceID string) ([]*agentsv1.BarkDestination, error)
	Get(ctx context.Context, workspaceID, id string) (*agentsv1.BarkDestination, error)

	// Create stores the Destination together with its credential in one
	// operation, so a Destination is never observable without its key when
	// persistence fails. It returns ErrKeyExists on a workspace key collision.
	Create(ctx context.Context, workspaceID string, dest *agentsv1.BarkDestination, cred Credential) (*agentsv1.BarkDestination, error)

	// Update replaces the mutable fields of an existing Destination. `key`,
	// `created_at` and the credential columns are left untouched.
	Update(ctx context.Context, workspaceID string, dest *agentsv1.BarkDestination) (*agentsv1.BarkDestination, error)

	Delete(ctx context.Context, workspaceID, id string) error

	// SetCredential replaces the stored credential and returns the Destination
	// with derived fields refreshed.
	SetCredential(ctx context.Context, workspaceID, id string, cred Credential) (*agentsv1.BarkDestination, error)

	// GetCredential returns the stored ciphertext, or ErrNoCredential when none
	// is set.
	GetCredential(ctx context.Context, workspaceID, id string) (Credential, error)
}
