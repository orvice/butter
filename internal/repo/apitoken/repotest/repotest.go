// Package repotest is a conformance suite for apitoken.Repository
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

	"go.orx.me/apps/butter/internal/repo/apitoken"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Factory returns a fresh, empty repository for one subtest.
type Factory func(t *testing.T) apitoken.Repository

// Run executes the conformance suite against the given repository factory.
func Run(t *testing.T, factory Factory) {
	ctx := context.Background()
	created := time.Now().UTC().Truncate(time.Millisecond).Add(-time.Hour)

	add := func(t *testing.T, repo apitoken.Repository, token *agentsv1.APIToken) *agentsv1.APIToken {
		t.Helper()
		if token.CreatedAt == nil {
			token.CreatedAt = timestamppb.New(created)
		}
		if err := repo.Create(ctx, token, "hash-"+token.GetId()); err != nil {
			t.Fatalf("Create %s: %v", token.GetId(), err)
		}
		return token
	}

	t.Run("CreateGetAndLookup", func(t *testing.T) {
		repo := factory(t)
		daemon := add(t, repo, &agentsv1.APIToken{
			Id: "1", WorkspaceId: "w1", Name: "laptop", Prefix: "btr_abc", Kind: agentsv1.APITokenKind_API_TOKEN_KIND_DAEMON,
			Scopes: []string{"daemon:connect", "b"}, DaemonRuntimeId: "rt-1", ExpiresAt: timestamppb.New(created.Add(24 * time.Hour)),
		})
		plain := add(t, repo, &agentsv1.APIToken{Id: "2", WorkspaceId: "w1", Name: "ci"})
		for _, want := range []*agentsv1.APIToken{daemon, plain} {
			if got, err := repo.Get(ctx, want.GetId()); err != nil || !proto.Equal(got, want) {
				t.Errorf("Get %s = %v, %v, want %v", want.GetId(), got, err, want)
			}
			if got, err := repo.Lookup(ctx, "hash-"+want.GetId()); err != nil || !proto.Equal(got, want) {
				t.Errorf("Lookup %s = %v, %v, want %v", want.GetId(), got, err, want)
			}
		}
	})

	t.Run("MissingIsNotFound", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.APIToken{Id: "1", WorkspaceId: "w1"})
		_, get := repo.Get(ctx, "nope")
		_, revoke := repo.Revoke(ctx, "nope")
		_, lookup := repo.Lookup(ctx, "hash-nope")
		_, blank := repo.Lookup(ctx, "")
		for name, err := range map[string]error{"get": get, "revoke": revoke, "lookup": lookup, "blank lookup": blank} {
			if !errors.Is(err, apitoken.ErrNotFound) {
				t.Errorf("%s: err = %v, want ErrNotFound", name, err)
			}
		}
		if err := repo.TouchLastUsed(ctx, "nope"); err != nil {
			t.Errorf("touching a missing token: %v", err)
		}
	})

	t.Run("ATakenIDIsRefused", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.APIToken{Id: "1", WorkspaceId: "w1", Name: "first"})
		if err := repo.Create(ctx, &agentsv1.APIToken{Id: "1", WorkspaceId: "w2", Name: "second"}, "other-hash"); err == nil {
			t.Error("a second token took the same ID")
		}
		if got, err := repo.Lookup(ctx, "hash-1"); err != nil || got.GetName() != "first" {
			t.Errorf("the first token = %v, %v", got, err)
		}
		if _, err := repo.Lookup(ctx, "other-hash"); !errors.Is(err, apitoken.ErrNotFound) {
			t.Errorf("the refused secret: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("RevokedTokensStayListedButDoNotAuthenticate", func(t *testing.T) {
		repo := factory(t)
		want := add(t, repo, &agentsv1.APIToken{Id: "1", WorkspaceId: "w1", Name: "ci"})
		want.Revoked = true
		for range 2 { // revoking again changes nothing
			if got, err := repo.Revoke(ctx, "1"); err != nil || !proto.Equal(got, want) {
				t.Fatalf("Revoke = %v, %v, want %v", got, err, want)
			}
		}
		if _, err := repo.Lookup(ctx, "hash-1"); !errors.Is(err, apitoken.ErrNotFound) {
			t.Errorf("Lookup: err = %v, want ErrNotFound", err)
		}
		if got, err := repo.List(ctx, "w1"); err != nil || len(got) != 1 || !proto.Equal(got[0], want) {
			t.Errorf("List = %v, %v", got, err)
		}
	})

	t.Run("TouchRecordsTheLastUse", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.APIToken{Id: "1", WorkspaceId: "w1"})
		add(t, repo, &agentsv1.APIToken{Id: "2", WorkspaceId: "w1"})
		before := time.Now().Add(-time.Second)
		if err := repo.TouchLastUsed(ctx, "1"); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.Get(ctx, "1"); err != nil || !got.GetLastUsedAt().AsTime().After(before) {
			t.Errorf("last use of the touched token = %v, %v", got.GetLastUsedAt(), err)
		}
		if got, err := repo.Get(ctx, "2"); err != nil || got.GetLastUsedAt() != nil {
			t.Errorf("last use of the other token = %v, %v", got.GetLastUsedAt(), err)
		}
	})

	t.Run("ListIsOldestFirst", func(t *testing.T) {
		repo := factory(t)
		for _, token := range []*agentsv1.APIToken{
			{Id: "late", WorkspaceId: "w1", CreatedAt: timestamppb.New(created.Add(2 * time.Minute))},
			{Id: "other", WorkspaceId: "w2", CreatedAt: timestamppb.New(created.Add(time.Minute))},
			{Id: "early", WorkspaceId: "w1", CreatedAt: timestamppb.New(created)},
		} {
			add(t, repo, token)
		}
		for workspaceID, want := range map[string][]string{
			"w1": {"early", "late"}, "w2": {"other"}, "w3": {},
			"": {"early", "other", "late"}, // every workspace
		} {
			tokens, err := repo.List(ctx, workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, token := range tokens {
				got = append(got, token.GetId())
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("List(%q) = %v, want %v", workspaceID, got, want)
			}
		}
	})
}
