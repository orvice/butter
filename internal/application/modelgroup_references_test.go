package application

// Reference guards for model groups (spec #553 decision 11): saved group:<id>
// references and provider-side membership must block unsafe deletes.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/modelgroup"
	"go.orx.me/apps/butter/internal/repo/config/memory"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	telegrammemory "go.orx.me/apps/butter/internal/repo/telegram/memory"
	runtimeautomation "go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func wireReferenceGuardedServices(t *testing.T, store *memory.Store, automations ModelGroupAutomationLister, telegram ModelGroupTelegramLister) (*ModelGroupServiceServer, *ModelProviderServiceServer) {
	t.Helper()
	guard := NewModelGroupReferenceGuard(store, store, automations, telegram)
	groupSvc := NewModelGroupServiceServer(store, store)
	groupSvc.SetReferenceGuard(guard)
	providerSvc := NewModelProviderServiceServer(store)
	providerSvc.SetModelGroupGuard(guard)
	return groupSvc, providerSvc
}

func seedProviderAndGroup(t *testing.T, ctx context.Context, store *memory.Store, groupSvc *ModelGroupServiceServer) (groupID string) {
	t.Helper()
	if _, err := store.CreateModelProvider(ctx, wsTest, &agentsv1.ModelProvider{
		Name: "openai", Type: "openai",
		Models: []*agentsv1.ModelConfig{
			{Name: "gpt-4o", Alias: "pro"},
			{Name: "gpt-4o-mini", Alias: "fast"},
		},
	}); err != nil {
		t.Fatalf("seed provider: %v", err)
	}
	created, err := groupSvc.CreateModelGroup(ctx, connect.NewRequest(&agentsv1.CreateModelGroupRequest{
		ModelGroup: sampleModelGroup("Primary", &agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"}),
	}))
	if err != nil {
		t.Fatalf("CreateModelGroup: %v", err)
	}
	return created.Msg.GetModelGroup().GetGroupId()
}

func TestModelGroupDeleteBlockedByAgentReference(t *testing.T) {
	store := memory.New()
	groupSvc, _ := wireReferenceGuardedServices(t, store, nil, nil)
	ctx := testCtx()
	groupID := seedProviderAndGroup(t, ctx, store, groupSvc)
	ref := modelgroup.Ref(groupID)

	if _, err := store.CreateAgent(ctx, wsTest, &agentsv1.Agent{
		Name: "parent", AgentId: "parent", Config: &agentsv1.AgentConfig{Model: ref},
	}); err != nil {
		t.Fatalf("seed parent agent: %v", err)
	}
	if _, err := store.CreateAgent(ctx, wsTest, &agentsv1.Agent{
		Name: "child", AgentId: "child", Config: &agentsv1.AgentConfig{Model: "gemini"},
	}); err != nil {
		t.Fatalf("seed child agent: %v", err)
	}
	if _, err := store.CreateAgent(ctx, wsTest, &agentsv1.Agent{
		Name: "sub", AgentId: "sub", Config: &agentsv1.AgentConfig{Model: ref},
	}); err != nil {
		t.Fatalf("seed sub-agent record: %v", err)
	}

	_, err := groupSvc.DeleteModelGroup(ctx, connect.NewRequest(&agentsv1.DeleteModelGroupRequest{GroupId: groupID}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("DeleteModelGroup error = %v, want FailedPrecondition", err)
	}
	if !strings.Contains(err.Error(), "parent") || !strings.Contains(err.Error(), "sub") {
		t.Fatalf("error should list referencing agents, got %q", err.Error())
	}
}

func TestModelGroupDeleteBlockedByAutomationAndTelegram(t *testing.T) {
	store := memory.New()
	autoRepo := runtimeautomation.NewMemoryDefinitionRepo()
	tgRepo := telegrammemory.New()
	groupSvc, _ := wireReferenceGuardedServices(t, store, autoRepo, tgRepo)
	ctx := testCtx()
	groupID := seedProviderAndGroup(t, ctx, store, groupSvc)
	ref := modelgroup.Ref(groupID)

	if err := autoRepo.Create(ctx, &agentsv1.Automation{
		Name: "nightly", WorkspaceId: wsTest,
		Steps: []*agentsv1.AutomationStep{{
			Name: "ask", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT,
			InvokeAgent: &agentsv1.AutomationInvokeAgentStep{AgentId: "agent-1", ModelOverride: ref},
		}},
	}); err != nil {
		t.Fatalf("seed automation: %v", err)
	}
	if _, err := tgRepo.CreateChannel(ctx, wsTest, &agentsv1.TelegramChannel{Id: "ch", Key: "bot", BotId: "1"}, telegramrepo.ChannelCredentials{}); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	if _, err := tgRepo.CreateDestination(ctx, wsTest, &agentsv1.TelegramDestination{
		Id: "dest-1", Key: "ops", ChannelId: "ch", ChatId: "-100",
		Config: &agentsv1.TelegramDestinationConfig{
			AgentId: "support", Model: "fast", SelectableModels: []string{"fast", ref},
		},
	}); err != nil {
		t.Fatalf("seed destination: %v", err)
	}

	_, err := groupSvc.DeleteModelGroup(ctx, connect.NewRequest(&agentsv1.DeleteModelGroupRequest{GroupId: groupID}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("DeleteModelGroup error = %v, want FailedPrecondition", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "automation") || !strings.Contains(msg, "telegram destination") {
		t.Fatalf("error should list automation and telegram, got %q", msg)
	}
}

func TestModelGroupDeleteAllowedWhenUnreferenced(t *testing.T) {
	store := memory.New()
	groupSvc, _ := wireReferenceGuardedServices(t, store, nil, nil)
	ctx := testCtx()
	groupID := seedProviderAndGroup(t, ctx, store, groupSvc)

	_, err := groupSvc.DeleteModelGroup(ctx, connect.NewRequest(&agentsv1.DeleteModelGroupRequest{GroupId: groupID}))
	if err != nil {
		t.Fatalf("DeleteModelGroup: %v", err)
	}
}

func TestModelGroupDeleteIgnoresOtherWorkspaceReferences(t *testing.T) {
	store := memory.New()
	groupSvc, _ := wireReferenceGuardedServices(t, store, nil, nil)
	ctx := testCtx()
	groupID := seedProviderAndGroup(t, ctx, store, groupSvc)
	ref := modelgroup.Ref(groupID)
	const otherWS = "ws-other"

	if _, err := store.CreateModelProvider(context.Background(), otherWS, &agentsv1.ModelProvider{
		Name: "openai", Type: "openai", Models: []*agentsv1.ModelConfig{{Name: "gpt-4o"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAgent(context.Background(), otherWS, &agentsv1.Agent{
		Name: "other", AgentId: "other", Config: &agentsv1.AgentConfig{Model: ref},
	}); err != nil {
		t.Fatal(err)
	}

	_, err := groupSvc.DeleteModelGroup(ctx, connect.NewRequest(&agentsv1.DeleteModelGroupRequest{GroupId: groupID}))
	if err != nil {
		t.Fatalf("cross-workspace reference should not block delete: %v", err)
	}
}

func TestModelGroupRenamePreservesReferencesForLaterDelete(t *testing.T) {
	store := memory.New()
	groupSvc, _ := wireReferenceGuardedServices(t, store, nil, nil)
	ctx := testCtx()
	groupID := seedProviderAndGroup(t, ctx, store, groupSvc)
	ref := modelgroup.Ref(groupID)

	got, err := store.GetModelGroup(ctx, wsTest, groupID)
	if err != nil {
		t.Fatal(err)
	}
	got.Name = "Renamed Display"
	_, err = groupSvc.UpdateModelGroup(ctx, connect.NewRequest(&agentsv1.UpdateModelGroupRequest{ModelGroup: got}))
	if err != nil {
		t.Fatalf("UpdateModelGroup rename: %v", err)
	}

	if _, err := store.CreateAgent(ctx, wsTest, &agentsv1.Agent{
		Name: "user", AgentId: "user", Config: &agentsv1.AgentConfig{Model: ref},
	}); err != nil {
		t.Fatal(err)
	}
	_, err = groupSvc.DeleteModelGroup(ctx, connect.NewRequest(&agentsv1.DeleteModelGroupRequest{GroupId: groupID}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("delete after rename should still see reference, got %v", err)
	}
}

func TestModelProviderDeleteAndModelRemovalBlockedByGroups(t *testing.T) {
	store := memory.New()
	groupSvc, providerSvc := wireReferenceGuardedServices(t, store, nil, nil)
	ctx := testCtx()
	_ = seedProviderAndGroup(t, ctx, store, groupSvc)

	_, err := providerSvc.DeleteModelProvider(ctx, connect.NewRequest(&agentsv1.DeleteModelProviderRequest{Name: "openai"}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("DeleteModelProvider error = %v, want FailedPrecondition", err)
	}
	if !strings.Contains(err.Error(), "Primary") {
		t.Fatalf("error should name the group, got %q", err.Error())
	}

	prev, err := store.GetModelProvider(ctx, wsTest, "openai")
	if err != nil {
		t.Fatal(err)
	}
	trimmed := proto.Clone(prev).(*agentsv1.ModelProvider)
	trimmed.Models = []*agentsv1.ModelConfig{{Name: "gpt-4o-mini", Alias: "fast"}}
	_, err = providerSvc.UpdateModelProvider(ctx, connect.NewRequest(&agentsv1.UpdateModelProviderRequest{ModelProvider: trimmed}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("UpdateModelProvider dropping model error = %v, want FailedPrecondition", err)
	}
}

func TestModelProviderAliasEditAllowedWhileGroupMemberUnchanged(t *testing.T) {
	store := memory.New()
	groupSvc, providerSvc := wireReferenceGuardedServices(t, store, nil, nil)
	ctx := testCtx()
	_ = seedProviderAndGroup(t, ctx, store, groupSvc)

	prev, err := store.GetModelProvider(ctx, wsTest, "openai")
	if err != nil {
		t.Fatal(err)
	}
	edited := proto.Clone(prev).(*agentsv1.ModelProvider)
	edited.Models[0].Alias = "premium"
	edited.Models[0].ContextWindowTokens = 128_000
	_, err = providerSvc.UpdateModelProvider(ctx, connect.NewRequest(&agentsv1.UpdateModelProviderRequest{ModelProvider: edited}))
	if err != nil {
		t.Fatalf("alias/capacity edit should be allowed: %v", err)
	}
}

func TestModelProviderRejectsReservedGroupPrefix(t *testing.T) {
	store := memory.New()
	_, providerSvc := wireReferenceGuardedServices(t, store, nil, nil)
	ctx := testCtx()

	_, err := providerSvc.CreateModelProvider(ctx, connect.NewRequest(&agentsv1.CreateModelProviderRequest{
		ModelProvider: &agentsv1.ModelProvider{
			Name: "bad", Type: "openai",
			Models: []*agentsv1.ModelConfig{{Name: "group:evil", Alias: "x"}},
		},
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("CreateModelProvider error = %v, want InvalidArgument", err)
	}

	_, err = providerSvc.CreateModelProvider(ctx, connect.NewRequest(&agentsv1.CreateModelProviderRequest{
		ModelProvider: &agentsv1.ModelProvider{
			Name: "bad2", Type: "openai",
			Models: []*agentsv1.ModelConfig{{Name: "gpt", Alias: "group:alias"}},
		},
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("CreateModelProvider alias error = %v, want InvalidArgument", err)
	}
}

func TestModelGroupReferenceListIsBounded(t *testing.T) {
	store := memory.New()
	groupSvc, _ := wireReferenceGuardedServices(t, store, nil, nil)
	ctx := testCtx()
	groupID := seedProviderAndGroup(t, ctx, store, groupSvc)
	ref := modelgroup.Ref(groupID)

	for i := range maxListedModelGroupReferences + 5 {
		if _, err := store.CreateAgent(ctx, wsTest, &agentsv1.Agent{
			Name: fmt.Sprintf("a%d", i), AgentId: fmt.Sprintf("a%d", i),
			Config: &agentsv1.AgentConfig{Model: ref},
		}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := groupSvc.DeleteModelGroup(ctx, connect.NewRequest(&agentsv1.DeleteModelGroupRequest{GroupId: groupID}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("error = %v, want FailedPrecondition", err)
	}
	if !strings.Contains(err.Error(), "and 5 more") {
		t.Fatalf("expected bounded list tail, got %q", err.Error())
	}
}

func TestNilModelGroupGuardIsPermissive(t *testing.T) {
	var guard *ModelGroupReferenceGuard
	if err := guard.CheckGroupDeletable(t.Context(), wsTest, "g1"); err != nil {
		t.Fatalf("nil guard blocked group delete: %v", err)
	}
	prev := &agentsv1.ModelProvider{Name: "p", Models: []*agentsv1.ModelConfig{{Name: "m"}}}
	if err := guard.CheckProviderDeletable(t.Context(), wsTest, prev); err != nil {
		t.Fatalf("nil guard blocked provider delete: %v", err)
	}
}

func TestModelGroupMembershipIgnoresOtherWorkspaceGroups(t *testing.T) {
	store := memory.New()
	groupSvc, providerSvc := wireReferenceGuardedServices(t, store, nil, nil)
	ctx := testCtx()
	_ = seedProviderAndGroup(t, ctx, store, groupSvc)

	const otherWS = "ws-other"
	otherCtx := workspace.WithID(context.Background(), otherWS)
	if _, err := store.CreateModelProvider(context.Background(), otherWS, &agentsv1.ModelProvider{
		Name: "openai", Type: "openai", Models: []*agentsv1.ModelConfig{{Name: "gpt-4o"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := groupSvc.CreateModelGroup(otherCtx, connect.NewRequest(&agentsv1.CreateModelGroupRequest{
		ModelGroup: sampleModelGroup("foreign", &agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"}),
	})); err != nil {
		t.Fatal(err)
	}

	trimmed, err := store.GetModelProvider(ctx, wsTest, "openai")
	if err != nil {
		t.Fatal(err)
	}
	trimmed.Models = []*agentsv1.ModelConfig{{Name: "gpt-4o-mini"}}
	_, err = providerSvc.UpdateModelProvider(ctx, connect.NewRequest(&agentsv1.UpdateModelProviderRequest{ModelProvider: trimmed}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("same-workspace group should block, got %v", err)
	}
	if !strings.Contains(err.Error(), "Primary") || strings.Contains(err.Error(), "foreign") {
		t.Fatalf("error should only name same-workspace group, got %q", err.Error())
	}
}
