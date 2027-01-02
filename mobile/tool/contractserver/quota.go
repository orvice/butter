package main

import (
	"context"

	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// quotaWorkspace is the only fixture Workspace with limits (ADR-0024): it has
// room for its seeded Agent and no other, and for no automation.
const quotaWorkspace = "quota"

func quotaLimits(ctx context.Context) (quota.Source, error) {
	limits := quotamemory.New()
	_, err := limits.Change(ctx, quotaWorkspace, quota.Limits{
		agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS:      {Max: 1},
		agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS: {Max: 0},
	}, nil)
	return limits, err
}

func init() {
	registerFixtureWorkspaces(fixtureWorkspace{ID: quotaWorkspace, Owner: true})
}
