// Package repotest is a conformance suite for workspace.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Factory returns a fresh, empty repository for one subtest.
type Factory func(t *testing.T) workspacerepo.Repository

// Run executes the conformance suite against the given repository factory.
func Run(t *testing.T, factory Factory) {
	ctx := context.Background()
	// Whole milliseconds, the coarsest precision a backend keeps.
	created := timestamppb.New(time.Now().UTC().Truncate(time.Millisecond).Add(-time.Hour))
	updated := timestamppb.New(created.AsTime().Add(time.Minute))

	add := func(t *testing.T, repo workspacerepo.Repository, id, slug string) *agentsv1.Workspace {
		t.Helper()
		ws := &agentsv1.Workspace{Id: id, Name: "Name of " + id, Slug: slug, Description: "about " + id, CreatedAt: created, UpdatedAt: created}
		got, err := repo.CreateWorkspace(ctx, ws)
		if err != nil || !proto.Equal(got, ws) {
			t.Fatalf("CreateWorkspace %s = %v, %v", id, got, err)
		}
		return ws
	}
	join := func(t *testing.T, repo workspacerepo.Repository, workspaceID, userID, role string) *agentsv1.WorkspaceMember {
		t.Helper()
		m := &agentsv1.WorkspaceMember{WorkspaceId: workspaceID, UserId: userID, Role: role, CreatedAt: created}
		got, err := repo.AddMember(ctx, m)
		if err != nil || !proto.Equal(got, m) {
			t.Fatalf("AddMember %s to %s = %v, %v", userID, workspaceID, got, err)
		}
		return m
	}

	t.Run("CreateAndGet", func(t *testing.T) {
		repo := factory(t)
		want := add(t, repo, "1", "ops")
		if got, err := repo.GetWorkspace(ctx, "1"); err != nil || !proto.Equal(got, want) {
			t.Errorf("GetWorkspace = %v, %v", got, err)
		}
		if got, err := repo.GetWorkspaceBySlug(ctx, "ops"); err != nil || !proto.Equal(got, want) {
			t.Errorf("GetWorkspaceBySlug = %v, %v", got, err)
		}
	})

	t.Run("IDsAndSlugsAreUnique", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, "1", "ops")
		second := add(t, repo, "2", "dev")
		for name, ws := range map[string]*agentsv1.Workspace{
			"id":   {Id: "1", Slug: "new"},
			"slug": {Id: "9", Slug: "ops"},
		} {
			if _, err := repo.CreateWorkspace(ctx, ws); !errors.Is(err, workspacerepo.ErrAlreadyExists) {
				t.Errorf("same %s: err = %v, want ErrAlreadyExists", name, err)
			}
		}
		if _, err := repo.UpdateWorkspace(ctx, &agentsv1.Workspace{Id: "2", Slug: "ops"}); !errors.Is(err, workspacerepo.ErrAlreadyExists) {
			t.Errorf("renaming to a taken slug: err = %v, want ErrAlreadyExists", err)
		}
		if got, err := repo.GetWorkspaceBySlug(ctx, "dev"); err != nil || !proto.Equal(got, second) {
			t.Errorf("after the refused rename = %v, %v", got, err)
		}
		if n, err := repo.CountWorkspaces(ctx); err != nil || n != 2 {
			t.Errorf("CountWorkspaces = %d, %v", n, err)
		}
	})

	t.Run("UpdateKeepsTheCreationTime", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, "1", "ops")
		// The dashboard sends only what the user can edit.
		want := &agentsv1.Workspace{Id: "1", Name: "Operations", Slug: "operations", CreatedAt: created, UpdatedAt: updated}
		got, err := repo.UpdateWorkspace(ctx, &agentsv1.Workspace{Id: "1", Name: "Operations", Slug: "operations", UpdatedAt: updated})
		if err != nil || !proto.Equal(got, want) {
			t.Errorf("UpdateWorkspace = %v, %v, want %v", got, err, want)
		}
		if got, err := repo.GetWorkspaceBySlug(ctx, "operations"); err != nil || !proto.Equal(got, want) {
			t.Errorf("by the new slug = %v, %v, want %v", got, err, want)
		}
		if _, err := repo.GetWorkspaceBySlug(ctx, "ops"); !errors.Is(err, workspacerepo.ErrNotFound) {
			t.Errorf("by the old slug: err = %v, want ErrNotFound", err)
		}
		add(t, repo, "2", "ops")
	})

	t.Run("MissingIsNotFound", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, "1", "ops")
		_, get := repo.GetWorkspace(ctx, "nope")
		_, bySlug := repo.GetWorkspaceBySlug(ctx, "nope")
		_, update := repo.UpdateWorkspace(ctx, &agentsv1.Workspace{Id: "nope", Slug: "nope"})
		_, member := repo.GetMember(ctx, "1", "nope")
		_, addTo := repo.AddMember(ctx, &agentsv1.WorkspaceMember{WorkspaceId: "nope", UserId: "ann", CreatedAt: created})
		_, role := repo.UpdateMember(ctx, &agentsv1.WorkspaceMember{WorkspaceId: "1", UserId: "nope"}, true)
		for name, err := range map[string]error{
			"get": get, "by slug": bySlug, "update": update, "delete": repo.DeleteWorkspace(ctx, "nope"),
			"member": member, "add member to": addTo, "update member": role, "remove member": repo.RemoveMember(ctx, "1", "nope", true),
		} {
			if !errors.Is(err, workspacerepo.ErrNotFound) {
				t.Errorf("%s: err = %v, want ErrNotFound", name, err)
			}
		}
		if ok, err := repo.IsMember(ctx, "nope", "ann"); err != nil || ok {
			t.Errorf("IsMember = %v, %v", ok, err)
		}
	})

	t.Run("WorkspacesAreListedBySlug", func(t *testing.T) {
		repo := factory(t)
		// Byte order, not a language's: upper case and '-' come first.
		want := []string{"B", "a-z", "a1", "aa", "b"}
		for i, slug := range []string{"aa", "b", "a-z", "B", "a1"} {
			add(t, repo, string(rune('1'+i)), slug)
		}
		all, err := repo.ListWorkspaces(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, ws := range all {
			got = append(got, ws.GetSlug())
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ListWorkspaces = %v, want %v", got, want)
		}
	})

	t.Run("Members", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, "w2", "dev")
		add(t, repo, "w1", "ops")
		join(t, repo, "w1", "bob", "member")
		join(t, repo, "w2", "ann", "member")
		ann := join(t, repo, "w1", "ann", "owner")

		if _, err := repo.AddMember(ctx, &agentsv1.WorkspaceMember{WorkspaceId: "w1", UserId: "ann", Role: "member"}); !errors.Is(err, workspacerepo.ErrAlreadyExists) {
			t.Errorf("joining twice: err = %v, want ErrAlreadyExists", err)
		}
		if got, err := repo.GetMember(ctx, "w1", "ann"); err != nil || !proto.Equal(got, ann) {
			t.Errorf("GetMember = %v, %v", got, err)
		}
		if ok, err := repo.IsMember(ctx, "w1", "bob"); err != nil || !ok {
			t.Errorf("IsMember = %v, %v", ok, err)
		}
		if ok, err := repo.IsMember(ctx, "w2", "bob"); err != nil || ok {
			t.Errorf("IsMember of another workspace = %v, %v", ok, err)
		}
		members, err := repo.ListMembers(ctx, "w1")
		if err != nil || len(members) != 2 || members[0].GetUserId() != "ann" || members[1].GetUserId() != "bob" {
			t.Errorf("ListMembers = %v, %v, want ann then bob", members, err)
		}
		memberships, err := repo.ListMembershipsForUser(ctx, "ann")
		if err != nil || len(memberships) != 2 || memberships[0].GetWorkspaceId() != "w1" || memberships[1].GetWorkspaceId() != "w2" {
			t.Errorf("ListMembershipsForUser = %v, %v, want w1 then w2", memberships, err)
		}

		// A role change says nothing about when the member joined.
		want := &agentsv1.WorkspaceMember{WorkspaceId: "w1", UserId: "ann", Role: "member", CreatedAt: created}
		if got, err := repo.UpdateMember(ctx, &agentsv1.WorkspaceMember{WorkspaceId: "w1", UserId: "ann", Role: "member"}, false); err != nil || !proto.Equal(got, want) {
			t.Errorf("UpdateMember = %v, %v, want %v", got, err, want)
		}
		if err := repo.RemoveMember(ctx, "w1", "ann", false); err != nil {
			t.Errorf("RemoveMember: %v", err)
		}
		if ok, err := repo.IsMember(ctx, "w1", "ann"); err != nil || ok {
			t.Errorf("IsMember after leaving = %v, %v", ok, err)
		}
		if ok, err := repo.IsMember(ctx, "w2", "ann"); err != nil || !ok {
			t.Errorf("leaving one workspace left the other: IsMember = %v, %v", ok, err)
		}
	})

	t.Run("DeleteRemovesTheMembers", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, "w1", "ops")
		add(t, repo, "w2", "dev")
		join(t, repo, "w1", "ann", "owner")
		join(t, repo, "w2", "ann", "owner")
		if err := repo.DeleteWorkspace(ctx, "w1"); err != nil {
			t.Fatalf("DeleteWorkspace: %v", err)
		}
		if _, err := repo.GetWorkspace(ctx, "w1"); !errors.Is(err, workspacerepo.ErrNotFound) {
			t.Errorf("GetWorkspace: err = %v, want ErrNotFound", err)
		}
		left, err := repo.ListMembershipsForUser(ctx, "ann")
		if err != nil || len(left) != 1 || left[0].GetWorkspaceId() != "w2" {
			t.Errorf("memberships left = %v, %v, want only w2", left, err)
		}
		// The ID and the slug are free again, and nobody is a member yet.
		add(t, repo, "w1", "ops")
		if members, err := repo.ListMembers(ctx, "w1"); err != nil || len(members) != 0 {
			t.Errorf("members of the new workspace = %v, %v", members, err)
		}
	})
}
