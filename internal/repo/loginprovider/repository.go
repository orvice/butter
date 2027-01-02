// Package loginprovider stores the OAuth providers that a global admin set up
// for signing in (ADR-0024). Those of the configuration file are not in here;
// internal/auth/signin puts the two together.
//
// The client secret is not in the public model. It gets here sealed by the
// secretbox keyring and leaves sealed.
package loginprovider

import (
	"context"
	"errors"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// ErrNotFound means that no admin set up this provider.
var ErrNotFound = errors.New("not found")

// Secret is a sealed client secret and the ID of the master key that sealed it.
type Secret struct {
	Ciphertext string
	KeyID      string
}

// Set reports whether there is a client secret.
func (s Secret) Set() bool { return s.Ciphertext != "" }

// Stored is a provider with its secret.
type Stored struct {
	Provider *agentsv1.LoginProvider
	Secret   Secret
}

// Repository stores one entry per provider name. `client_secret_set`, `source`
// and `updated_at` are made on every read and ignored on writes.
type Repository interface {
	// List returns all entries by name.
	List(ctx context.Context) ([]Stored, error)

	// Put creates or replaces the entry of provider.name. The secret is replaced
	// too, in the same write, so that it always belongs to the client_id next to
	// it.
	Put(ctx context.Context, provider *agentsv1.LoginProvider, secret Secret) (*agentsv1.LoginProvider, error)

	// Delete removes an entry, or returns ErrNotFound.
	Delete(ctx context.Context, name string) error
}

// Derive fills in the fields of provider that are not stored.
func Derive(provider *agentsv1.LoginProvider, secret Secret) {
	provider.ClientSecretSet = secret.Set()
	provider.Source = agentsv1.LoginProviderSource_LOGIN_PROVIDER_SOURCE_ADMIN
}
