// Package storagequota tells whether the storage of a workspace has room for images,
// before a run that would store them (BUTTER-36, ADR-0024).
//
// The images are stored once the run goes on, whatever others stored meanwhile. So a
// workspace can pass its limit by what the runs at the same time carry, at most 20 MiB
// each.
package storagequota

import (
	"context"

	"butterfly.orx.me/core/log"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/repo/quota"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Checker checks images. A nil Checker lets all of them pass.
type Checker struct{ storage quota.Storage }

func New(storage quota.Storage) *Checker { return &Checker{storage: storage} }

// Check returns an *quota.ExceededError if the workspace has no room for the images
// in the input of a run. Text and small images are stored in the database and do not
// count: for those nothing is asked, so they always pass.
func (c *Checker) Check(ctx context.Context, workspaceID string, parts []*genai.Part) error {
	var sizes []int64
	for _, part := range parts {
		if part != nil && part.InlineData != nil {
			sizes = append(sizes, int64(len(part.InlineData.Data)))
		}
	}
	return c.CheckSizes(ctx, workspaceID, sizes...)
}

// CheckSizes is Check for images that are not there yet, by their size in bytes.
//
// Like the limits on runs, this one does not hold while the database does not answer.
func (c *Checker) CheckSizes(ctx context.Context, workspaceID string, sizes ...int64) error {
	var needed int64
	for _, size := range sizes {
		if size > sessionstore.InlineLimit {
			needed += size
		}
	}
	if c == nil || workspaceID == "" || needed == 0 {
		return nil
	}
	limit, err := c.storage.Limit(ctx, workspaceID, agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES)
	if err == nil && limit.Unlimited {
		return nil
	}
	var used map[string]int64
	if err == nil {
		used, err = c.storage.StorageUsed(ctx, workspaceID)
	}
	if err != nil {
		log.FromContext(ctx).Warn("the storage of a workspace could not be checked; its images are stored anyway", "workspace_id", workspaceID, "err", err)
		return nil
	}
	return limit.CheckMore(used[workspaceID], needed)
}
