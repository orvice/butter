// Package repotest is a conformance suite for quota.Repository implementations.
package repotest

import (
	"errors"
	"reflect"
	"testing"

	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	agents      = agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS
	automations = agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS
	skills      = agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS
)

// Run executes the suite. factory returns an empty repository.
func Run(t *testing.T, factory func(t *testing.T) quota.Repository) {
	unlimited := quota.Limit{Unlimited: true}
	change := func(t *testing.T, repo quota.Repository, workspaceID string, set quota.Limits, remove ...agentsv1.QuotaResource) quota.Limits {
		t.Helper()
		before, err := repo.Change(t.Context(), workspaceID, set, remove)
		if err != nil {
			t.Fatal(err)
		}
		return before
	}
	check := func(t *testing.T, what string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	limit := func(t *testing.T, repo quota.Repository, workspaceID string, resource agentsv1.QuotaResource, want quota.Limit) {
		t.Helper()
		got, err := repo.Limit(t.Context(), workspaceID, resource)
		if err != nil {
			t.Fatal(err)
		}
		check(t, "the limit of "+workspaceID+" on "+resource.String(), got, want)
	}

	t.Run("NothingIsLimitedAtFirst", func(t *testing.T) {
		repo := factory(t)
		limit(t, repo, "ws", agents, unlimited)
		limit(t, repo, "", agents, unlimited)
		got, err := repo.Get(t.Context(), "ws")
		if err != nil {
			t.Fatal(err)
		}
		check(t, "Get", got, quota.Limits{})
		all, err := repo.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		check(t, "List", all, map[string]quota.Limits{})
	})

	t.Run("AWorkspacesOwnLimitComesFirst", func(t *testing.T) {
		repo := factory(t)
		change(t, repo, "", quota.Limits{agents: {Max: 50}, automations: {Max: 20}, skills: unlimited})
		change(t, repo, "big", quota.Limits{agents: {Max: 100}, automations: unlimited, skills: {Max: 0}})
		limit(t, repo, "big", agents, quota.Limit{Max: 100})
		limit(t, repo, "big", automations, unlimited)
		limit(t, repo, "big", skills, quota.Limit{Max: 0})
		limit(t, repo, "ws", agents, quota.Limit{Max: 50})
		limit(t, repo, "ws", automations, quota.Limit{Max: 20})
		limit(t, repo, "ws", skills, unlimited)
		limit(t, repo, "", agents, quota.Limit{Max: 50})
	})

	t.Run("AChangeLeavesTheRest", func(t *testing.T) {
		repo := factory(t)
		check(t, "before the first change", change(t, repo, "ws", quota.Limits{agents: {Max: 1}, automations: {Max: 2}}), quota.Limits{})
		before := change(t, repo, "ws", quota.Limits{agents: {Max: 3}, skills: unlimited}, automations)
		check(t, "before the second change", before, quota.Limits{agents: {Max: 1}, automations: {Max: 2}})
		got, err := repo.Get(t.Context(), "ws")
		if err != nil {
			t.Fatal(err)
		}
		check(t, "Get", got, quota.Limits{agents: {Max: 3}, skills: unlimited})
		change(t, repo, "", quota.Limits{agents: {Max: 9}})
		all, err := repo.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		check(t, "List", all, map[string]quota.Limits{"": {agents: {Max: 9}}, "ws": {agents: {Max: 3}, skills: unlimited}})

		// Without a limit of its own the workspace follows the global one again.
		change(t, repo, "ws", nil, agents, skills)
		limit(t, repo, "ws", agents, quota.Limit{Max: 9})
		if all, err = repo.List(t.Context()); err != nil {
			t.Fatal(err)
		}
		check(t, "List after the last is removed", all, map[string]quota.Limits{"": {agents: {Max: 9}}})
	})

	t.Run("ANegativeLimitChangesNothing", func(t *testing.T) {
		repo := factory(t)
		change(t, repo, "ws", quota.Limits{agents: {Max: 1}})
		if _, err := repo.Change(t.Context(), "ws", quota.Limits{agents: {Max: 2}, skills: {Max: -1}}, nil); !errors.Is(err, quota.ErrNegative) {
			t.Errorf("Change = %v", err)
		}
		limit(t, repo, "ws", agents, quota.Limit{Max: 1})
	})
}
