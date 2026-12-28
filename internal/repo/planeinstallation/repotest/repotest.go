// Package repotest is a conformance suite for planeinstallation.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	repo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Apps are the Plane Apps the suite installs, by ID, with their workspaces. A
// backend that checks them must have them.
var Apps = map[string]string{"app": "ws", "app-2": "ws", "app-3": "ws-2"}

func installation(app, planeWorkspace, external string) *agentsv1.PlaneInstallation {
	return &agentsv1.PlaneInstallation{AppId: app, PlaneWorkspaceId: planeWorkspace, AppInstallationId: external}
}

// Run executes the conformance suite; factory returns a repository that has
// Apps, but no installation.
func Run(t *testing.T, factory func(t *testing.T) repo.Repository) {
	// Whole milliseconds, the coarsest precision a backend keeps.
	expiry := time.Now().UTC().Truncate(time.Millisecond).Add(time.Hour)
	install := func(t *testing.T, r repo.Repository, in *agentsv1.PlaneInstallation, tokens repo.Tokens) *agentsv1.PlaneInstallation {
		t.Helper()
		out, err := r.Upsert(t.Context(), Apps[in.GetAppId()], in.GetAppId(), in, tokens)
		if err != nil {
			t.Fatalf("Upsert %v: %v", in, err)
		}
		return out
	}
	token := func(t *testing.T, r repo.Repository, external string) repo.TokenMaterial {
		t.Helper()
		m, err := r.GetRuntimeToken(t.Context(), "ws", "app", external)
		if err != nil {
			t.Fatalf("GetRuntimeToken %s: %v", external, err)
		}
		return m
	}

	t.Run("InstallationsRoundTrip", func(t *testing.T) {
		r := factory(t)
		in := installation("app", "pw", "ext")
		in.Id, in.WorkspaceSlug, in.AppBotUserId, in.AppBotName = "inst", "team", "bot", "机器人"
		in.GrantedScopes, in.Status, in.CredentialState = []string{"read", "write"}, "installed", "valid"
		created := install(t, r, in, repo.Tokens{AccessToken: "secret", ExpiresAt: expiry})
		want := proto.Clone(in).(*agentsv1.PlaneInstallation)
		want.InstalledAt, want.UpdatedAt, want.TokenExpiresAt = created.GetInstalledAt(), created.GetUpdatedAt(), repo.Timestamp(expiry)
		if created.GetInstalledAt() == nil || created.GetUpdatedAt() == nil || !proto.Equal(created, want) {
			t.Errorf("Upsert = %v, want %v", created, want)
		}
		if got, err := r.Get(t.Context(), "ws", "inst"); err != nil || !proto.Equal(got, created) {
			t.Errorf("Get = %v, %v", got, err)
		}
		if got, err := r.GetScoped(t.Context(), "ws", "app", "ext"); err != nil || !proto.Equal(got, created) {
			t.Errorf("GetScoped = %v, %v", got, err)
		}
		if m := token(t, r, "ext"); m.AccessToken != "secret" || !m.ExpiresAt.Equal(expiry) || m.Revision != 1 ||
			m.WorkspaceID != "ws" || m.AppID != "app" || m.InstallationID != "ext" {
			t.Errorf("GetRuntimeToken returned another token: revision %d, expiry %v, of %s/%s/%s", m.Revision, m.ExpiresAt, m.WorkspaceID, m.AppID, m.InstallationID)
		}
		if generated := install(t, r, installation("app", "pw-2", "ext-2"), repo.Tokens{AccessToken: "x"}); generated.GetId() == "" || generated.GetTokenExpiresAt() != nil {
			t.Errorf("without an ID and an expiry: %v", generated)
		}
		if m := token(t, r, "ext-2"); !m.ExpiresAt.IsZero() {
			t.Errorf("an unknown expiry became %v", m.ExpiresAt)
		}
	})

	t.Run("InstallingAgainReplacesIt", func(t *testing.T) {
		r := factory(t)
		first := install(t, r, installation("app", "pw", "ext"), repo.Tokens{AccessToken: "one", ExpiresAt: expiry})
		old := token(t, r, "ext")
		again := installation("app", "pw", "ext-new")
		again.Id, again.Status = "ignored", "installed"
		second := install(t, r, again, repo.Tokens{AccessToken: "two"})
		if second.GetId() != first.GetId() || !proto.Equal(second.GetInstalledAt(), first.GetInstalledAt()) ||
			second.GetStatus() != "installed" || second.GetAppInstallationId() != "ext-new" || second.GetTokenExpiresAt() != nil {
			t.Errorf("Upsert = %v, was %v", second, first)
		}
		if _, err := r.GetScoped(t.Context(), "ws", "app", "ext"); !errors.Is(err, repo.ErrNotFound) {
			t.Errorf("the replaced installation: %v, want ErrNotFound", err)
		}
		if m := token(t, r, "ext-new"); m.AccessToken != "two" || m.Revision != 2 {
			t.Errorf("the token after installing again has revision %d", m.Revision)
		}
		// A refresh that began before must not replace the new token.
		if _, err := r.CASRuntimeToken(t.Context(), "ws", "app", "ext-new", old.Revision, repo.Tokens{AccessToken: "late"}); !errors.Is(err, repo.ErrTokenCAS) {
			t.Errorf("a late refresh: %v, want ErrTokenCAS", err)
		}
	})

	t.Run("ExternalInstallationsHaveOneOwner", func(t *testing.T) {
		r := factory(t)
		install(t, r, installation("app", "pw", "ext"), repo.Tokens{AccessToken: "one"})
		install(t, r, installation("app", "pw-2", "ext-2"), repo.Tokens{AccessToken: "two"})
		for _, in := range []*agentsv1.PlaneInstallation{
			installation("app-2", "pw", "ext"),
			installation("app-3", "pw", "ext"),
			installation("app", "pw-3", "ext"),
			installation("app", "pw-2", "ext"),
		} {
			if _, err := r.Upsert(t.Context(), Apps[in.GetAppId()], in.GetAppId(), in, repo.Tokens{AccessToken: "x"}); !errors.Is(err, repo.ErrConflict) {
				t.Errorf("taking it over as %v: %v, want ErrConflict", in, err)
			}
		}
		if token(t, r, "ext").AccessToken != "one" || token(t, r, "ext-2").AccessToken != "two" {
			t.Error("a refused installation changed a token")
		}
	})

	t.Run("IdentityIsRequired", func(t *testing.T) {
		r := factory(t)
		for _, in := range []*agentsv1.PlaneInstallation{installation("", "pw", "ext"), installation("app-2", "pw", "ext"), installation("app", "", "ext"), installation("app", "pw", "")} {
			if _, err := r.Upsert(t.Context(), "ws", "app", in, repo.Tokens{AccessToken: "x"}); !errors.Is(err, repo.ErrConflict) {
				t.Errorf("Upsert %v: %v, want ErrConflict", in, err)
			}
		}
	})

	t.Run("OneOfManyRefreshesWins", func(t *testing.T) {
		r := factory(t)
		before := install(t, r, installation("app", "pw", "ext"), repo.Tokens{AccessToken: "old", ExpiresAt: expiry})
		const refreshes = 6
		var wg sync.WaitGroup
		results := make([]error, refreshes)
		for i := range refreshes {
			wg.Go(func() {
				m, err := r.CASRuntimeToken(t.Context(), "ws", "app", "ext", 1, repo.Tokens{AccessToken: "new", ExpiresAt: expiry.Add(time.Hour)})
				if err == nil && (m.AccessToken != "new" || m.Revision != 2 || !m.ExpiresAt.Equal(expiry.Add(time.Hour))) {
					t.Errorf("CASRuntimeToken returned revision %d, expiry %v", m.Revision, m.ExpiresAt)
				}
				results[i] = err
			})
		}
		wg.Wait()
		won := 0
		for _, err := range results {
			if err == nil {
				won++
			} else if !errors.Is(err, repo.ErrTokenCAS) {
				t.Errorf("CASRuntimeToken: %v, want ErrTokenCAS", err)
			}
		}
		if won != 1 {
			t.Errorf("%d refreshes won", won)
		}
		after, err := r.Get(t.Context(), "ws", before.GetId())
		if err != nil || !after.GetTokenExpiresAt().AsTime().Equal(expiry.Add(time.Hour)) || after.GetUpdatedAt().AsTime().Before(before.GetUpdatedAt().AsTime()) {
			t.Errorf("Get after a refresh = %v, %v", after, err)
		}
	})

	t.Run("ScopesAndOrder", func(t *testing.T) {
		r := factory(t)
		for i, id := range []string{"b", "a"} {
			in := installation("app", []string{"pw-1", "pw-2"}[i], "ext-"+id)
			in.Id = id
			install(t, r, in, repo.Tokens{AccessToken: id})
		}
		install(t, r, installation("app-2", "pw-1", "ext-c"), repo.Tokens{AccessToken: "c"})
		list, err := r.List(t.Context(), "ws", "app")
		if err != nil || len(list) != 2 || list[0].GetId() != "a" || list[1].GetId() != "b" {
			t.Errorf("List = %v, %v, want a and b", list, err)
		}
		if list, err := r.List(t.Context(), "ws-2", "app"); err != nil || len(list) != 0 {
			t.Errorf("List from another workspace = %v, %v", list, err)
		}
		if _, err := r.Get(t.Context(), "ws-2", "a"); !errors.Is(err, repo.ErrNotFound) {
			t.Errorf("Get from another workspace: %v, want ErrNotFound", err)
		}
		for _, s := range [][3]string{{"ws-2", "app", "ext-a"}, {"ws", "app-2", "ext-a"}, {"ws", "app", "ext-c"}, {"", "app", "ext-a"}, {"ws", "app", ""}} {
			_, scoped := r.GetScoped(t.Context(), s[0], s[1], s[2])
			_, runtime := r.GetRuntimeToken(t.Context(), s[0], s[1], s[2])
			_, cas := r.CASRuntimeToken(t.Context(), s[0], s[1], s[2], 1, repo.Tokens{AccessToken: "x"})
			for name, err := range map[string]error{"GetScoped": scoped, "GetRuntimeToken": runtime, "CASRuntimeToken": cas} {
				if !errors.Is(err, repo.ErrNotFound) {
					t.Errorf("%s %q: %v, want ErrNotFound", name, s, err)
				}
			}
		}
	})
}
