package application

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/config/memory"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func seedOpenAIProvider(t *testing.T, store *memory.Store, models ...*agentsv1.ModelConfig) {
	t.Helper()
	if _, err := store.CreateModelProvider(context.Background(), wsTest, &agentsv1.ModelProvider{
		Name:   "openai",
		Type:   "openai",
		Models: models,
	}); err != nil {
		t.Fatalf("seed provider: %v", err)
	}
}

func sampleModelGroup(name string, members ...*agentsv1.ModelGroupMember) *agentsv1.ModelGroup {
	return &agentsv1.ModelGroup{
		Name:    name,
		Members: members,
	}
}

func TestModelGroupServiceRoundTripAndRenamePreservesID(t *testing.T) {
	store := memory.New()
	seedOpenAIProvider(t, store,
		&agentsv1.ModelConfig{Name: "gpt-4o", Alias: "pro"},
		&agentsv1.ModelConfig{Name: "gpt-4o-mini"},
	)
	svc := NewModelGroupServiceServer(store, store)
	ctx := testCtx()

	created, err := svc.CreateModelGroup(ctx, connect.NewRequest(&agentsv1.CreateModelGroupRequest{
		ModelGroup: sampleModelGroup("Primary", &agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"}),
	}))
	if err != nil {
		t.Fatalf("CreateModelGroup: %v", err)
	}
	if created.Msg.GetModelGroup().GetGroupId() == "" {
		t.Fatal("expected group_id")
	}
	if created.Msg.GetModelGroup().GetFirstOutputTimeoutSeconds() != 0 {
		t.Fatalf("default timeout field = %d, want 0 (interpreted as 60s at runtime)", created.Msg.GetModelGroup().GetFirstOutputTimeoutSeconds())
	}

	renamed := proto.Clone(created.Msg.GetModelGroup()).(*agentsv1.ModelGroup)
	renamed.Name = "Renamed"
	renamed.Members = []*agentsv1.ModelGroupMember{{Provider: "openai", Model: "gpt-4o-mini"}}
	renamed.FirstOutputTimeoutSeconds = 90
	updated, err := svc.UpdateModelGroup(ctx, connect.NewRequest(&agentsv1.UpdateModelGroupRequest{ModelGroup: renamed}))
	if err != nil {
		t.Fatalf("UpdateModelGroup: %v", err)
	}
	if updated.Msg.GetModelGroup().GetGroupId() != created.Msg.GetModelGroup().GetGroupId() {
		t.Fatal("group_id changed on rename")
	}
	if updated.Msg.GetModelGroup().GetFirstOutputTimeoutSeconds() != 90 {
		t.Fatalf("timeout = %d, want 90", updated.Msg.GetModelGroup().GetFirstOutputTimeoutSeconds())
	}
}

func TestModelGroupServiceValidationRejectsInvalidWrites(t *testing.T) {
	store := memory.New()
	seedOpenAIProvider(t, store, &agentsv1.ModelConfig{Name: "gpt-4o"})
	svc := NewModelGroupServiceServer(store, store)
	ctx := testCtx()

	cases := []struct {
		name  string
		group *agentsv1.ModelGroup
	}{
		{"empty_members", sampleModelGroup("x")},
		{"unknown_provider", sampleModelGroup("x", &agentsv1.ModelGroupMember{Provider: "missing", Model: "gpt-4o"})},
		{"unknown_model", sampleModelGroup("x", &agentsv1.ModelGroupMember{Provider: "openai", Model: "missing"})},
		{"duplicate_member", sampleModelGroup("x",
			&agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"},
			&agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"},
		)},
		{"timeout_too_large", func() *agentsv1.ModelGroup {
			g := sampleModelGroup("x", &agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"})
			g.FirstOutputTimeoutSeconds = 4000
			return g
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.CreateModelGroup(ctx, connect.NewRequest(&agentsv1.CreateModelGroupRequest{ModelGroup: tc.group}))
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("CreateModelGroup error = %v, want InvalidArgument", err)
			}
		})
	}

	_, err := svc.CreateModelGroup(ctx, connect.NewRequest(&agentsv1.CreateModelGroupRequest{
		ModelGroup: sampleModelGroup("dup", &agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"}),
	}))
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err = svc.CreateModelGroup(ctx, connect.NewRequest(&agentsv1.CreateModelGroupRequest{
		ModelGroup: sampleModelGroup("DuP", &agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"}),
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("duplicate name error = %v, want InvalidArgument", err)
	}
}

func TestModelGroupServiceWorkspaceIsolation(t *testing.T) {
	store := memory.New()
	seedOpenAIProvider(t, store, &agentsv1.ModelConfig{Name: "gpt-4o"})
	const otherWS = "ws-other"
	if _, err := store.CreateModelProvider(context.Background(), otherWS, &agentsv1.ModelProvider{
		Name: "openai", Type: "openai", Models: []*agentsv1.ModelConfig{{Name: "gpt-4o"}},
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewModelGroupServiceServer(store, store)

	created, err := svc.CreateModelGroup(testCtx(), connect.NewRequest(&agentsv1.CreateModelGroupRequest{
		ModelGroup: sampleModelGroup("g1", &agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"}),
	}))
	if err != nil {
		t.Fatal(err)
	}
	otherCtx := workspace.WithID(context.Background(), otherWS)
	_, err = svc.GetModelGroup(otherCtx, connect.NewRequest(&agentsv1.GetModelGroupRequest{GroupId: created.Msg.GetModelGroup().GetGroupId()}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-workspace get = %v, want NotFound", err)
	}
}

func TestModelGroupServiceReloadFailureRollsBackUpdate(t *testing.T) {
	store := memory.New()
	seedOpenAIProvider(t, store, &agentsv1.ModelConfig{Name: "gpt-4o"})
	created, err := store.CreateModelGroup(context.Background(), wsTest, sampleModelGroup("stored",
		&agentsv1.ModelGroupMember{Provider: "openai", Model: "gpt-4o"}))
	if err != nil {
		t.Fatal(err)
	}

	runtime := &failOnceRuntime{err: errors.New("reload failed")}
	svc := NewModelGroupServiceServer(store, store)
	svc.SetRuntime(runtime)

	update := proto.Clone(created).(*agentsv1.ModelGroup)
	update.Name = "changed"
	_, err = svc.UpdateModelGroup(testCtx(), connect.NewRequest(&agentsv1.UpdateModelGroupRequest{ModelGroup: update}))
	if connect.CodeOf(err) != connect.CodeInternal {
		t.Fatalf("UpdateModelGroup error = %v, want Internal", err)
	}
	got, err := store.GetModelGroup(context.Background(), wsTest, created.GetGroupId())
	if err != nil {
		t.Fatal(err)
	}
	if got.GetName() != "stored" {
		t.Fatalf("name after rollback = %q, want stored", got.GetName())
	}
}
