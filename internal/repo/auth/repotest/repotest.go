// Package repotest is a conformance suite for auth.UserRepository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/auth"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Factory returns a fresh, empty repository for one subtest.
type Factory func(t *testing.T) auth.UserRepository

// Run executes the conformance suite against the given repository factory.
func Run(t *testing.T, factory Factory) {
	ctx := context.Background()
	created := time.Now().UTC().Truncate(time.Millisecond).Add(-time.Hour)
	updated := created.Add(time.Minute)

	add := func(t *testing.T, repo auth.UserRepository, user *agentsv1.User) {
		t.Helper()
		user.CreatedAt = timestamppb.New(created)
		user.UpdatedAt = timestamppb.New(created)
		if err := repo.CreateUser(ctx, user, "hash-"+user.GetId()); err != nil {
			t.Fatalf("CreateUser %s: %v", user.GetId(), err)
		}
	}

	t.Run("CreateAndFind", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.User{Id: "1", Username: "ann", DisplayName: "Ann", Email: "ann@example.com", Role: "admin", Provider: "github", ExternalId: "gh-1"})
		byName, hash, err := repo.FindUserByUsername(ctx, "ann")
		if err != nil || hash != "hash-1" || byName.GetId() != "1" || byName.GetRole() != "admin" || !byName.GetCreatedAt().AsTime().Equal(created) {
			t.Fatalf("FindUserByUsername = %v, %q, %v", byName, hash, err)
		}
		if u, hash, err := repo.FindUserByID(ctx, "1"); err != nil || hash != "hash-1" || u.GetEmail() != "ann@example.com" {
			t.Fatalf("FindUserByID = %v, %q, %v", u, hash, err)
		}
		if u, err := repo.FindUserByExternalID(ctx, "github", "gh-1"); err != nil || u.GetId() != "1" {
			t.Fatalf("FindUserByExternalID = %v, %v", u, err)
		}
	})

	t.Run("MissingUserIsNotFound", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.User{Id: "1", Username: "local"})
		_, _, byName := repo.FindUserByUsername(ctx, "nope")
		_, byID := repo.GetUser(ctx, "nope")
		_, byExternal := repo.FindUserByExternalID(ctx, "github", "nope")
		_, byBlank := repo.FindUserByExternalID(ctx, "", "")
		_, password := repo.UpdateUserPassword(ctx, "nope", "h", updated)
		_, profile := repo.UpdateUserProfile(ctx, "nope", "n", nil, updated)
		_, disabled := repo.SetUserDisabled(ctx, "nope", true, updated)
		for name, err := range map[string]error{"username": byName, "id": byID, "external id": byExternal, "blank external id": byBlank, "password": password, "profile": profile, "disabled": disabled} {
			if !errors.Is(err, auth.ErrUserNotFound) {
				t.Errorf("%s: err = %v, want ErrUserNotFound", name, err)
			}
		}
	})

	t.Run("IdentitiesAreUnique", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.User{Id: "1", Username: "ann", Provider: "github", ExternalId: "x"})
		add(t, repo, &agentsv1.User{Id: "2", Username: "local-a"})
		// Users without a provider do not collide with each other, nor does
		// one external ID under two providers.
		add(t, repo, &agentsv1.User{Id: "3", Username: "local-b"})
		add(t, repo, &agentsv1.User{Id: "4", Username: "bob", Provider: "google", ExternalId: "x"})
		for name, user := range map[string]*agentsv1.User{
			"id":          {Id: "1", Username: "new"},
			"username":    {Id: "9", Username: "ann"},
			"external id": {Id: "9", Username: "new", Provider: "github", ExternalId: "x"},
		} {
			if err := repo.CreateUser(ctx, user, "h"); !errors.Is(err, auth.ErrUserAlreadyExists) {
				t.Errorf("same %s: err = %v, want ErrUserAlreadyExists", name, err)
			}
		}
		if n, err := repo.CountUsers(ctx); err != nil || n != 4 {
			t.Errorf("CountUsers = %d, %v", n, err)
		}
	})

	t.Run("Updates", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.User{Id: "1", Username: "ann", AvatarUrl: "a.png"})
		u, err := repo.UpdateUserProfile(ctx, "1", "Ann", nil, updated)
		if err != nil || u.GetDisplayName() != "Ann" || u.GetAvatarUrl() != "a.png" || !u.GetUpdatedAt().AsTime().Equal(updated) {
			t.Fatalf("UpdateUserProfile = %v, %v", u, err)
		}
		blank := ""
		if u, err = repo.UpdateUserProfile(ctx, "1", "Ann", &blank, updated); err != nil || u.GetAvatarUrl() != "" {
			t.Fatalf("clearing the avatar = %v, %v", u, err)
		}
		if u, err = repo.SetUserDisabled(ctx, "1", true, updated); err != nil || !u.GetDisabled() {
			t.Fatalf("SetUserDisabled = %v, %v", u, err)
		}
		if _, err = repo.UpdateUserPassword(ctx, "1", "new-hash", updated); err != nil {
			t.Fatalf("UpdateUserPassword: %v", err)
		}
		u, hash, err := repo.FindUserByID(ctx, "1")
		if err != nil || hash != "new-hash" || !u.GetDisabled() || !u.GetCreatedAt().AsTime().Equal(created) {
			t.Fatalf("after the updates = %v, %q, %v", u, hash, err)
		}
	})

	t.Run("GetUsersReturnsTheOnesThatExist", func(t *testing.T) {
		repo := factory(t)
		for _, id := range []string{"1", "2", "3"} {
			add(t, repo, &agentsv1.User{Id: id, Username: "user-" + id})
		}
		users, err := repo.GetUsers(ctx, []string{"3", "nope", "1", "1"})
		var names []string
		for _, u := range users {
			names = append(names, u.GetUsername())
		}
		slices.Sort(names)
		if err != nil || !slices.Equal(names, []string{"user-1", "user-3"}) {
			t.Errorf("GetUsers = %v, %v", names, err)
		}
		if users, err := repo.GetUsers(ctx, nil); err != nil || len(users) != 0 {
			t.Errorf("GetUsers of nobody = %v, %v", users, err)
		}
	})

	t.Run("ListIsOldestFirst", func(t *testing.T) {
		repo := factory(t)
		for i, id := range []string{"late", "early"} {
			at := timestamppb.New(created.Add(-time.Duration(i) * time.Minute))
			if err := repo.CreateUser(ctx, &agentsv1.User{Id: id, Username: id, CreatedAt: at, UpdatedAt: at}, ""); err != nil {
				t.Fatal(err)
			}
		}
		users, err := repo.ListUsers(ctx)
		if err != nil || len(users) != 2 || users[0].GetId() != "early" {
			t.Fatalf("ListUsers = %v, %v", users, err)
		}
	})
}
