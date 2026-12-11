package repotest

import (
	"testing"

	configrepo "go.orx.me/apps/butter/internal/repo/config"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/protobuf/proto"
)

// ModelGroupFactory returns a fresh, empty repository for one subtest.
type ModelGroupFactory func(t *testing.T) configrepo.ModelGroupRepository

// RunModelGroups exercises ModelGroup persistence through the shared
// repository interface so memory and Mongo implementations keep the same wire
// behavior.
func RunModelGroups(t *testing.T, factory ModelGroupFactory) {
	const workspaceID = "ws-groups"
	const otherWorkspace = "ws-groups-other"
	ctx := t.Context()

	sampleGroup := func(name string) *agentsv1.ModelGroup {
		return &agentsv1.ModelGroup{
			Name: name,
			Members: []*agentsv1.ModelGroupMember{
				{Provider: "openai", Model: "gpt-4o"},
				{Provider: "gemini", Model: "gemini-2.5-pro"},
			},
			FirstOutputTimeoutSeconds: 0,
		}
	}

	t.Run("create_round_trip", func(t *testing.T) {
		repo := factory(t)
		created, err := repo.CreateModelGroup(ctx, workspaceID, sampleGroup("primary"))
		if err != nil {
			t.Fatal(err)
		}
		if created.GetGroupId() == "" {
			t.Fatal("expected server-generated group_id")
		}
		if created.GetWorkspaceId() != workspaceID {
			t.Fatalf("workspace_id = %q, want %q", created.GetWorkspaceId(), workspaceID)
		}

		got, err := repo.GetModelGroup(ctx, workspaceID, created.GetGroupId())
		if err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(created, got) {
			t.Fatalf("GetModelGroup = %v, want %v", got, created)
		}

		listed, err := repo.ListModelGroups(ctx, workspaceID)
		if err != nil || len(listed) != 1 {
			t.Fatalf("list = (%v, %v), want one group", listed, err)
		}
		if listed[0].GetGroupId() != created.GetGroupId() {
			t.Fatalf("listed group_id = %q, want %q", listed[0].GetGroupId(), created.GetGroupId())
		}

		across, err := repo.ListModelGroupsAcrossWorkspaces(ctx)
		if err != nil || len(across) != 1 {
			t.Fatalf("list across workspaces = (%v, %v), want one group", across, err)
		}
	})

	t.Run("rename_preserves_group_id", func(t *testing.T) {
		repo := factory(t)
		created, err := repo.CreateModelGroup(ctx, workspaceID, sampleGroup("before"))
		if err != nil {
			t.Fatal(err)
		}
		created.Name = "after"
		created.Members = []*agentsv1.ModelGroupMember{{Provider: "openai", Model: "gpt-4o-mini"}}
		created.FirstOutputTimeoutSeconds = 120

		updated, err := repo.UpdateModelGroup(ctx, workspaceID, created)
		if err != nil {
			t.Fatal(err)
		}
		if updated.GetGroupId() != created.GetGroupId() {
			t.Fatalf("group_id changed from %q to %q", created.GetGroupId(), updated.GetGroupId())
		}
		reloaded, err := repo.GetModelGroup(ctx, workspaceID, created.GetGroupId())
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.GetName() != "after" || reloaded.GetFirstOutputTimeoutSeconds() != 120 {
			t.Fatalf("reload = %+v, want renamed group with timeout 120", reloaded)
		}
		if len(reloaded.GetMembers()) != 1 || reloaded.GetMembers()[0].GetModel() != "gpt-4o-mini" {
			t.Fatalf("members = %+v, want single updated member", reloaded.GetMembers())
		}
	})

	t.Run("workspace_isolation", func(t *testing.T) {
		repo := factory(t)
		created, err := repo.CreateModelGroup(ctx, workspaceID, sampleGroup("only-here"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.GetModelGroup(ctx, otherWorkspace, created.GetGroupId()); err == nil {
			t.Fatal("expected not found in other workspace")
		}
		other, err := repo.ListModelGroups(ctx, otherWorkspace)
		if err != nil {
			t.Fatal(err)
		}
		if len(other) != 0 {
			t.Fatalf("other workspace list = %d groups, want 0", len(other))
		}
	})

	t.Run("delete", func(t *testing.T) {
		repo := factory(t)
		created, err := repo.CreateModelGroup(ctx, workspaceID, sampleGroup("ephemeral"))
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.DeleteModelGroup(ctx, workspaceID, created.GetGroupId()); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.GetModelGroup(ctx, workspaceID, created.GetGroupId()); err == nil {
			t.Fatal("expected not found after delete")
		}
	})
}
