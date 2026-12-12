package app

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	adkrunner "google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
)

func TestConfigRuntimeReloadRunnerPlumbsModelGroups(t *testing.T) {
	ctx := context.Background()
	store := NewConfigStore()
	if _, err := store.CreateModelProvider(ctx, "ws-a", &agentsv1.ModelProvider{
		Name: "openai", Type: "openai", Models: []*agentsv1.ModelConfig{{Name: "gpt-4o"}},
	}); err != nil {
		t.Fatal(err)
	}

	svc := application.NewModelGroupServiceServer(store, store)
	cfg := &config.AppConfig{}
	runnerSvc, err := runner.NewService(ctx, nil, nil, nil, nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatal(err)
	}
	runtime := NewConfigRuntime(store, cfg)
	runtime.SetRunnerService(runnerSvc)
	svc.SetRuntime(runtime)

	ctx = workspace.WithID(ctx, "ws-a")
	created, err := svc.CreateModelGroup(ctx, connect.NewRequest(&agentsv1.CreateModelGroupRequest{
		ModelGroup: &agentsv1.ModelGroup{
			Name:    "primary",
			Members: []*agentsv1.ModelGroupMember{{Provider: "openai", Model: "gpt-4o"}},
		},
	}))
	if err != nil {
		t.Fatalf("CreateModelGroup: %v", err)
	}

	groups := runnerSvc.ModelGroups()
	if len(groups) != 1 {
		t.Fatalf("runner model groups = %d, want 1", len(groups))
	}
	if groups[0].GetGroupId() != created.Msg.GetModelGroup().GetGroupId() {
		t.Fatalf("runner group_id = %q, want %q", groups[0].GetGroupId(), created.Msg.GetModelGroup().GetGroupId())
	}
}
