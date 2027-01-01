package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/agentop"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/repo/quota"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Each store of the memory backend has to be given its limits, and the one for
// agents the operations that go with them.
func TestTheMemoryBackendKeepsToTheLimits(t *testing.T) {
	_, handlers := SetupRoutes(&config.AppConfig{}, daemon.NewRegistry())
	st := newMemoryStorage("owner")
	handlers.Wire(&BootstrapResult{
		QuotaRepo: st.quotaRepo, WorkspaceRepo: st.wsRepo, AutomationDefRepo: st.automationDefRepo,
		SkillRepo: st.skillRepo, AgentOperationRepo: st.agentOpRepo,
	})
	ctx := t.Context()
	agents := handlers.configStore
	for resource, create := range map[agentsv1.QuotaResource]func() error{
		agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS: func() error {
			_, err := agents.CreateAgent(ctx, "ws", &agentsv1.Agent{AgentId: "a", Name: "a"})
			return err
		},
		agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS: func() error {
			return st.automationDefRepo.Create(ctx, &agentsv1.Automation{WorkspaceId: "ws", Name: "a"})
		},
		agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS: func() error {
			_, err := st.skillRepo.Create(ctx, "ws", &agentsv1.Skill{Name: "a"}, "")
			return err
		},
		agentsv1.QuotaResource_QUOTA_RESOURCE_WORKSPACES_PER_USER: func() error {
			_, err := st.wsRepo.CreateWorkspaceFor(ctx, &agentsv1.Workspace{Id: "ws", Slug: "ws"}, "ann", false)
			return err
		},
	} {
		if _, err := st.quotaRepo.Change(ctx, "", quota.Limits{resource: {Max: 0}}, nil); err != nil {
			t.Fatal(err)
		}
		var exceeded *quota.ExceededError
		if err := create(); !errors.As(err, &exceeded) || exceeded.Resource != resource {
			t.Errorf("creating one of %s = %v", resource, err)
		}
		if _, err := st.quotaRepo.Change(ctx, "", nil, []agentsv1.QuotaResource{resource}); err != nil {
			t.Fatal(err)
		}
	}

	for i := range configrepo.DeletedAgentsKept + 1 {
		id := fmt.Sprint("a", i)
		if _, err := agents.CreateAgent(ctx, "ws", &agentsv1.Agent{
			AgentId: id, Name: id, LifecycleStatus: agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED, DeletedAt: timestamppb.New(time.Unix(int64(i), 0)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.agentOpRepo.Create(ctx, "ws", &agentsv1.AgentOperation{Id: "op", WorkspaceId: "ws", AgentId: "a0"}); err != nil {
		t.Fatal(err)
	}
	if purged, err := agents.PurgeDeletedAgents(ctx, "ws"); err != nil || len(purged) != 1 {
		t.Errorf("PurgeDeletedAgents = %v, %v", purged, err)
	}
	if _, err := st.agentOpRepo.Get(ctx, "ws", "op"); !errors.Is(err, agentop.ErrNotFound) {
		t.Errorf("the operation of the purged agent: %v", err)
	}
}
