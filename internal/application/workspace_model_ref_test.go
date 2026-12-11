package application

import (
	"testing"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/modelgroup"
	"go.orx.me/apps/butter/internal/repo/config/memory"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func seedModelCatalog(t *testing.T, store *memory.Store) string {
	t.Helper()
	ctx := workspace.WithID(t.Context(), wsTest)
	if _, err := store.CreateModelProvider(ctx, wsTest, &agentsv1.ModelProvider{
		Name: "openai", Models: []*agentsv1.ModelConfig{{Name: "gpt-4o", Alias: "fast"}},
	}); err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateModelGroup(ctx, wsTest, &agentsv1.ModelGroup{
		Name:    "Primary",
		Members: []*agentsv1.ModelGroupMember{{Provider: "openai", Model: "gpt-4o"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return modelgroup.Ref(group.GetGroupId())
}

func TestValidateWorkspaceGroupModelRef(t *testing.T) {
	store := memory.New()
	ref := seedModelCatalog(t, store)
	ctx := workspace.WithID(t.Context(), wsTest)
	otherCtx := workspace.WithID(t.Context(), "ws-other")

	if err := ValidateWorkspaceGroupModelRef(ctx, wsTest, ref, "model_override", store); err != nil {
		t.Fatalf("valid group: %v", err)
	}
	if err := ValidateWorkspaceGroupModelRef(ctx, wsTest, "fast", "model_override", store); err != nil {
		t.Fatalf("alias should pass through: %v", err)
	}
	if err := ValidateWorkspaceGroupModelRef(ctx, wsTest, modelgroup.Ref("missing"), "model_override", store); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unknown group = %v, want InvalidArgument", err)
	}
	if err := ValidateWorkspaceGroupModelRef(otherCtx, "ws-other", ref, "model_override", store); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("foreign workspace group = %v, want InvalidArgument", err)
	}
}

func TestWorkspaceModelRefAllowed(t *testing.T) {
	store := memory.New()
	ref := seedModelCatalog(t, store)
	ctx := workspace.WithID(t.Context(), wsTest)

	ok, err := WorkspaceModelRefAllowed(ctx, store, store, wsTest, "fast")
	if err != nil || !ok {
		t.Fatalf("alias: ok=%v err=%v", ok, err)
	}
	ok, err = WorkspaceModelRefAllowed(ctx, store, store, wsTest, ref)
	if err != nil || !ok {
		t.Fatalf("group: ok=%v err=%v", ok, err)
	}
	ok, err = WorkspaceModelRefAllowed(ctx, store, store, wsTest, modelgroup.Ref("nope"))
	if err != nil || ok {
		t.Fatalf("unknown group: ok=%v err=%v", ok, err)
	}
	ok, err = WorkspaceModelRefAllowed(ctx, store, store, "ws-other", ref)
	if err != nil || ok {
		t.Fatalf("foreign workspace: ok=%v err=%v", ok, err)
	}
}
