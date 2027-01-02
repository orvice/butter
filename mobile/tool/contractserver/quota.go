package main

import (
	"context"
	"time"

	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/storagequota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// The only fixture Workspaces with limits (ADR-0024).
const (
	// quotaWorkspace has room for its seeded Agent and no other, and for no automation.
	quotaWorkspace = "quota"
	// spentWorkspace has no runs left for 24 hours, and stores at most 1 KiB.
	spentWorkspace = "quota-spent"
	spentAgentID   = "spender"
	spentSession   = "sess-spent"
)

// quotaFixture is what the stores and the entry points ask for the limits, wired as
// internal/app does it for the memory backend.
type quotaFixture struct {
	limits      *quotamemory.Store
	invocations *invocationmemory.Store
	gate        *admission.Gate
	images      *storagequota.Checker
}

func newQuotaFixture(ctx context.Context, agentRepo *configmemory.Store) (*quotaFixture, error) {
	limits := quotamemory.New()
	for workspace, set := range map[string]quota.Limits{
		quotaWorkspace: {
			agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS:      {Max: 1},
			agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS: {Max: 0},
		},
		spentWorkspace: {
			agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY:  {Max: 0},
			agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: 1 << 10},
		},
	} {
		if _, err := limits.Change(ctx, workspace, set, nil); err != nil {
			return nil, err
		}
	}
	agentRepo.SetLimits(limits)
	if _, err := agentRepo.CreateAgent(ctx, spentWorkspace, &agentsv1.Agent{
		AgentId: spentAgentID, Name: "quota-spender", Config: &agentsv1.AgentConfig{Model: chatModel},
	}); err != nil {
		return nil, err
	}
	invocations := invocationmemory.New().WithOwner("contract-fixture")
	return &quotaFixture{
		limits:      limits,
		invocations: invocations,
		gate:        admission.New(limits, invocations, admission.NewMemory(time.Minute)),
		images:      storagequota.New(limits),
	}, nil
}

func init() {
	registerFixtureWorkspaces(
		fixtureWorkspace{ID: quotaWorkspace, Owner: true},
		fixtureWorkspace{ID: spentWorkspace, NoSeedAgent: true},
	)
}
