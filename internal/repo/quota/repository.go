// Package quota stores the limits of BUTTER-33 (ADR-0024): how much of the
// platform one workspace or one user may take.
//
// The stores that create what is limited check it themselves, in the transaction
// that creates it, so that no way to create something goes past a limit and
// requests at the same time do not exceed it together.
package quota

import (
	"context"
	"errors"
	"fmt"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Limit is how many of something there may be.
type Limit struct {
	Unlimited bool
	Max       int64
}

// Check refuses one more when used of them are there. The error is an
// *ExceededError.
func (l Limit) Check(resource agentsv1.QuotaResource, used int64) error {
	if l.Unlimited || used < l.Max {
		return nil
	}
	return &ExceededError{Resource: resource, Used: used, Max: l.Max}
}

// Limits are limits by what they are for. What is missing is not set.
type Limits map[agentsv1.QuotaResource]Limit

// ExceededError is the refusal to create something because of a limit.
type ExceededError struct {
	Resource  agentsv1.QuotaResource
	Used, Max int64
}

// names complete "at most 50 …".
var names = map[agentsv1.QuotaResource]string{
	agentsv1.QuotaResource_QUOTA_RESOURCE_WORKSPACES_PER_USER: "workspaces per user",
	agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS:              "agents per workspace",
	agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS:         "automations per workspace",
	agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS:              "skills per workspace",
}

func (e *ExceededError) Error() string {
	name, ok := names[e.Resource]
	if !ok {
		name = e.Resource.String()
	}
	return fmt.Sprintf("limit reached: at most %d %s, and %d are in use", e.Max, name, e.Used)
}

// ErrNegative is a limit below zero.
var ErrNegative = errors.New("a limit cannot be negative")

// Source tells which limit holds.
type Source interface {
	// Limit returns the limit of the workspace on resource: its own if it has
	// one, else the global one, else none. An empty workspaceID asks for the
	// global one, which is the only one for what is limited per user.
	Limit(ctx context.Context, workspaceID string, resource agentsv1.QuotaResource) (Limit, error)
}

// Repository stores the limits. An empty workspaceID stands for the global ones.
type Repository interface {
	Source
	// Get returns the limits that are set there, and not what follows from them.
	Get(ctx context.Context, workspaceID string) (Limits, error)
	// List returns the limits of every workspace that has any, and the global
	// ones under the empty ID.
	List(ctx context.Context) (map[string]Limits, error)
	// Change sets some limits, removes others and leaves the rest. It returns
	// those that were set before, all or nothing.
	Change(ctx context.Context, workspaceID string, set Limits, remove []agentsv1.QuotaResource) (before Limits, err error)
}

// Check is what a memory store does before it creates something, while it holds
// its lock. Without a source nothing is limited.
func Check(ctx context.Context, source Source, workspaceID string, resource agentsv1.QuotaResource, used int) error {
	if source == nil {
		return nil
	}
	limit, err := source.Limit(ctx, workspaceID, resource)
	if err != nil {
		return err
	}
	return limit.Check(resource, int64(used))
}
