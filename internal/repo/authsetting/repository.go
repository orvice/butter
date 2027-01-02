// Package authsetting stores the settings for signing in that a global admin
// made in the dashboard (ADR-0025). They belong to the whole deployment, not to
// a workspace. What is unset in them comes from the configuration file, which
// internal/auth/signin knows; this package does not.
package authsetting

import (
	"context"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Repository persists the one settings document.
type Repository interface {
	// Get returns the settings, or an empty message if there are none yet.
	Get(ctx context.Context) (*agentsv1.AuthSettings, error)

	// Put replaces the settings and returns what was stored.
	Put(ctx context.Context, settings *agentsv1.AuthSettings) (*agentsv1.AuthSettings, error)
}
