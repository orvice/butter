// Package deploymentsetting stores the addresses of the deployment that a global
// admin set in the dashboard (ADR-0025). internal/publicurl knows what applies
// where there is none.
package deploymentsetting

import (
	"context"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Repository persists the one settings document.
type Repository interface {
	// Get returns the settings, or an empty message if there are none yet.
	Get(ctx context.Context) (*agentsv1.DeploymentSettings, error)

	// Put replaces the settings and returns what was stored.
	Put(ctx context.Context, settings *agentsv1.DeploymentSettings) (*agentsv1.DeploymentSettings, error)
}
