package quota_test

import (
	"context"
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	configpostgres "go.orx.me/apps/butter/internal/repo/config/postgres"
	configrepotest "go.orx.me/apps/butter/internal/repo/config/repotest"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	"go.orx.me/apps/butter/internal/repo/quota/repotest"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	skillmemory "go.orx.me/apps/butter/internal/repo/skill/memory"
	skillpostgres "go.orx.me/apps/butter/internal/repo/skill/postgres"
	"go.orx.me/apps/butter/internal/runtime/automation"
	automationpostgres "go.orx.me/apps/butter/internal/runtime/automation/postgres"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// limited is a memory store, which has to be given its limits.
type limited interface{ SetLimits(quota.Source) }

// inMemory returns the store with limits of its own.
func inMemory[S limited](store S) (S, quota.Repository) {
	limits := quotamemory.New()
	store.SetLimits(limits)
	return store, limits
}

func agentStore(agents configrepo.AgentRepository, limits quota.Repository) repotest.Store {
	return repotest.Store{
		Limits: limits,
		Create: func(ctx context.Context, workspaceID, name string) error {
			_, err := agents.CreateAgent(ctx, workspaceID, &agentsv1.Agent{AgentId: name, Name: name})
			return err
		},
		Delete: agents.DeleteAgent,
		Count:  agents.CountAgents,
	}
}

func automationStore(automations automation.DefinitionRepo, limits quota.Repository) repotest.Store {
	return repotest.Store{
		Limits: limits,
		Create: func(ctx context.Context, workspaceID, name string) error {
			return automations.Create(ctx, &agentsv1.Automation{WorkspaceId: workspaceID, Name: name})
		},
		Delete: func(ctx context.Context, workspaceID, name string) error {
			_, err := automations.Delete(ctx, workspaceID, name)
			return err
		},
		Count: automations.Count,
	}
}

func skillStore(skills skillrepo.Repository, limits quota.Repository) repotest.Store {
	return repotest.Store{
		Limits: limits,
		Create: func(ctx context.Context, workspaceID, name string) error {
			_, err := skills.Create(ctx, workspaceID, &agentsv1.Skill{Name: name}, "content of "+name)
			return err
		},
		Delete: skills.Delete,
		Count:  skills.Count,
	}
}

func TestStoresKeepToTheLimits(t *testing.T) {
	const (
		agents      = agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS
		automations = agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS
		skills      = agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS
	)
	run := func(name string, resource agentsv1.QuotaResource, taken error, factory func(t *testing.T) repotest.Store) {
		t.Run(name, func(t *testing.T) { repotest.RunStore(t, resource, taken, factory) })
	}
	run("MemoryAgents", agents, configrepo.ErrAlreadyExists, func(*testing.T) repotest.Store { return agentStore(inMemory(configmemory.New())) })
	run("MemoryAutomations", automations, automation.ErrAutomationAlreadyExists, func(*testing.T) repotest.Store {
		return automationStore(inMemory(automation.NewMemoryDefinitionRepo()))
	})
	run("MemorySkills", skills, skillrepo.ErrAlreadyExists, func(*testing.T) repotest.Store { return skillStore(inMemory(skillmemory.New())) })
	run("PostgresAgents", agents, configrepo.ErrAlreadyExists, func(t *testing.T) repotest.Store {
		client, _ := pgtest.New(t)
		return agentStore(configpostgres.New(client, nil), quotapostgres.New(client))
	})
	run("PostgresAutomations", automations, automation.ErrAutomationAlreadyExists, func(t *testing.T) repotest.Store {
		client, _ := pgtest.New(t)
		return automationStore(automationpostgres.NewDefinitionRepo(client), quotapostgres.New(client))
	})
	run("PostgresSkills", skills, skillrepo.ErrAlreadyExists, func(t *testing.T) repotest.Store {
		client, _ := pgtest.New(t)
		return skillStore(skillpostgres.New(client, skillrepo.NewMemoryContentStore()), quotapostgres.New(client))
	})
}

func TestDeletedAgents(t *testing.T) {
	t.Run("Memory", func(t *testing.T) {
		configrepotest.RunDeletedAgents(t, func(*testing.T) (configrepo.AgentRepository, quota.Repository) {
			return inMemory(configmemory.New())
		})
	})
	t.Run("Postgres", func(t *testing.T) {
		configrepotest.RunDeletedAgents(t, func(t *testing.T) (configrepo.AgentRepository, quota.Repository) {
			client, _ := pgtest.New(t)
			return configpostgres.New(client, nil), quotapostgres.New(client)
		})
	})
}
