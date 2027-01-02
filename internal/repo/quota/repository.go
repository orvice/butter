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

// CheckMore refuses needed more bytes when used are stored. Nothing is refused that
// needs no more.
func (l Limit) CheckMore(used, needed int64) error {
	if l.Unlimited || needed <= 0 || used+needed <= l.Max {
		return nil
	}
	return &ExceededError{Resource: agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES, Used: used, Max: l.Max, Requested: needed}
}

// Limits are limits by what they are for. What is missing is not set.
type Limits map[agentsv1.QuotaResource]Limit

// ExceededError is the refusal to create something because of a limit.
type ExceededError struct {
	Resource  agentsv1.QuotaResource
	Used, Max int64
	Requested int64 // bytes of storage; 0 for what is counted
}

// Refusal is what to answer in a conversation when err says that a limit kept a
// message from running, and empty for any other error. The agent has not run then: the
// limits are checked before it starts, and what its tools run into goes to the model.
func Refusal(err error) string {
	exceeded, ok := errors.AsType[*ExceededError](err)
	if !ok {
		return ""
	}
	return fmt.Sprintf("Not run — %s. Try again when there is room.", exceeded)
}

// Exceeded reports whether a limit on resource refused err's request.
func Exceeded(err error, resource agentsv1.QuotaResource) bool {
	var exceeded *ExceededError
	return errors.As(err, &exceeded) && exceeded.Resource == resource
}

// ErrUnknown is the error of a count that is out of reach while everything else
// works.
var ErrUnknown = errors.New("the usage is not known at the moment")

// names complete "at most 50 …".
var names = map[agentsv1.QuotaResource]string{
	agentsv1.QuotaResource_QUOTA_RESOURCE_WORKSPACES_PER_USER: "workspaces per user",
	agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS:              "agents per workspace",
	agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS:         "automations per workspace",
	agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS:              "skills per workspace",
	agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS:     "agent runs at the same time per workspace",
	agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY:        "agent runs in 24 hours per workspace",
}

func (e *ExceededError) Error() string {
	if e.Resource == agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES {
		return fmt.Sprintf("limit reached: at most %s of storage per workspace; %s are in use, and this needs %s", size(e.Max), size(e.Used), size(e.Requested))
	}
	name, ok := names[e.Resource]
	if !ok {
		name = e.Resource.String()
	}
	return fmt.Sprintf("limit reached: at most %d %s, and %d are in use", e.Max, name, e.Used)
}

func size(bytes int64) string {
	n, unit := float64(bytes), "bytes"
	for _, larger := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if n < 1024 {
			break
		}
		n, unit = n/1024, larger
	}
	if unit == "bytes" {
		return fmt.Sprintf("%d bytes", bytes)
	}
	return fmt.Sprintf("%.1f %s", n, unit)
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

// Storage tells how much of the storage is in use, and how much there may be.
type Storage interface {
	Source
	// StorageUsed returns the bytes that QUOTA_RESOURCE_STORAGE_BYTES counts, by
	// workspace: the kept versions of agent files, the files of skills, and the
	// large images of sessions. An empty workspaceID asks for every workspace.
	// Those that store nothing are missing or have 0.
	StorageUsed(ctx context.Context, workspaceID string) (map[string]int64, error)
}

// Repository stores the limits. An empty workspaceID stands for the global ones.
type Repository interface {
	Storage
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
