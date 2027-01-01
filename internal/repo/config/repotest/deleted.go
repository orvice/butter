package repotest

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// RunDeletedAgents exercises what becomes of agents with the lifecycle status
// DELETED. The factory also returns the limits the repository keeps to.
func RunDeletedAgents(t *testing.T, factory func(t *testing.T) (configrepo.AgentRepository, quota.Repository)) {
	const (
		active  = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_ACTIVE
		deleted = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED
	)
	epoch := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// add creates an agent that was deleted so many minutes after the epoch.
	add := func(t *testing.T, repo configrepo.AgentRepository, ws, id string, minute int) {
		t.Helper()
		a := create(t, repo, ws, newAgent(id, id))
		a.LifecycleStatus, a.DeletedAt = deleted, timestamppb.New(epoch.Add(time.Duration(minute)*time.Minute))
		_, err := repo.UpdateAgentCAS(t.Context(), ws, a, a.GetVersion())
		must(t, err)
	}
	counts := func(t *testing.T, repo configrepo.AgentRepository, ws string, want int64) {
		t.Helper()
		if got, err := repo.CountAgents(t.Context(), ws); err != nil || got[ws] != want {
			t.Errorf("CountAgents(%s) = %v, %v, want %d", ws, got, err, want)
		}
	}
	change := func(t *testing.T, repo configrepo.AgentRepository, id string, status agentsv1.AgentLifecycleStatus,
		write func(*agentsv1.Agent) (*agentsv1.Agent, error)) error {
		t.Helper()
		a, err := repo.GetAgent(t.Context(), "ws", id)
		must(t, err)
		a.LifecycleStatus = status
		if status != deleted {
			a.DeletedAt = nil
		}
		_, err = write(a)
		return err
	}

	t.Run("they_do_not_count_until_they_are_restored", func(t *testing.T) {
		repo, limits := factory(t)
		_, err := limits.Change(t.Context(), "", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS: {Max: 1}}, nil)
		must(t, err)
		add(t, repo, "ws", "old", 0)
		counts(t, repo, "ws", 0)
		create(t, repo, "ws", newAgent("new", "new"))

		restore := func(a *agentsv1.Agent) (*agentsv1.Agent, error) {
			return repo.RestoreAgentCAS(t.Context(), "ws", a, a.GetVersion())
		}
		var exceeded *quota.ExceededError
		if err := change(t, repo, "old", active, restore); !errors.As(err, &exceeded) || exceeded.Used != 1 {
			t.Errorf("restoring one too many = %v", err)
		}
		if a, err := repo.GetAgent(t.Context(), "ws", "old"); err != nil || a.GetLifecycleStatus() != deleted {
			t.Errorf("after the refusal = %v, %v", a, err)
		}
		// Undoing a deletion is not limited.
		must(t, change(t, repo, "old", active, func(a *agentsv1.Agent) (*agentsv1.Agent, error) {
			return repo.UpdateAgentCAS(t.Context(), "ws", a, a.GetVersion())
		}))
		counts(t, repo, "ws", 2)

		must(t, change(t, repo, "new", deleted, func(a *agentsv1.Agent) (*agentsv1.Agent, error) {
			return repo.UpdateAgent(t.Context(), "ws", a)
		}))
		counts(t, repo, "ws", 1)
		must(t, repo.DeleteAgent(t.Context(), "ws", "old"))
		must(t, change(t, repo, "new", active, restore))
		counts(t, repo, "ws", 1)
	})

	t.Run("restoring_needs_the_right_version", func(t *testing.T) {
		repo, _ := factory(t)
		add(t, repo, "ws", "a", 0)
		if _, err := repo.RestoreAgentCAS(t.Context(), "ws", newAgent("a", "a"), 7); !errors.Is(err, configrepo.ErrVersionConflict) {
			t.Errorf("another version: %v", err)
		}
		if _, err := repo.RestoreAgentCAS(t.Context(), "ws", newAgent("b", "b"), 0); !errors.Is(err, configrepo.ErrNotFound) {
			t.Errorf("no such agent: %v", err)
		}
	})

	t.Run("only_the_last_are_kept", func(t *testing.T) {
		repo, _ := factory(t)
		create(t, repo, "ws", newAgent("alive", "alive"))
		for i := range configrepo.DeletedAgentsKept {
			add(t, repo, "ws", fmt.Sprint("a", i), i+1)
		}
		purge := func(want ...string) {
			t.Helper()
			got, err := repo.PurgeDeletedAgents(t.Context(), "ws")
			must(t, err)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("PurgeDeletedAgents = %v, want %v", got, want)
			}
		}
		purge()
		// Created last, but deleted first.
		add(t, repo, "ws", "first", 0)
		add(t, repo, "other", "first", 0)
		purge("first")
		purge()
		if _, err := repo.GetAgent(t.Context(), "ws", "first"); !errors.Is(err, configrepo.ErrNotFound) {
			t.Errorf("the purged agent: %v", err)
		}
		if _, err := repo.GetAgent(t.Context(), "other", "first"); err != nil {
			t.Errorf("that of another workspace: %v", err)
		}
		for id, want := range map[string]bool{"first": true, "a0": false, "alive": false} {
			if got, err := repo.AgentIDPurged(t.Context(), "ws", id); err != nil || got != want {
				t.Errorf("AgentIDPurged(%s) = %v, %v", id, got, err)
			}
		}
		if got, err := repo.AgentIDPurged(t.Context(), "other", "first"); err != nil || got {
			t.Errorf("AgentIDPurged of the other workspace = %v, %v", got, err)
		}

		// The ID can be used again, and be purged again.
		add(t, repo, "ws", "first", 1000)
		purge("a0")
		for i := range configrepo.DeletedAgentsKept {
			add(t, repo, "ws", fmt.Sprint("b", i), 1001+i)
		}
		if got, err := repo.PurgeDeletedAgents(t.Context(), "ws"); err != nil || len(got) != configrepo.DeletedAgentsKept || !slices.Contains(got, "first") {
			t.Errorf("PurgeDeletedAgents = %v, %v", got, err)
		}
	})
}
