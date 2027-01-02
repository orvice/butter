// Package repotest is a conformance suite every loginprovider.Repository must
// pass.
package repotest

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/loginprovider"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Run executes the suite. It starts with an empty repository.
func Run(t *testing.T, repo loginprovider.Repository) {
	t.Helper()
	ctx := t.Context()
	list := func() []loginprovider.Stored {
		t.Helper()
		got, err := repo.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	put := func(p *agentsv1.LoginProvider, secret loginprovider.Secret) *agentsv1.LoginProvider {
		t.Helper()
		in := proto.Clone(p)
		stored, err := repo.Put(ctx, p, secret)
		if err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(p, in) {
			t.Errorf("Put changed its argument to %v", p)
		}
		return stored
	}

	if got := list(); len(got) != 0 {
		t.Fatalf("an empty repository lists %v", got)
	}
	if err := repo.Delete(ctx, "github"); !errors.Is(err, loginprovider.ErrNotFound) {
		t.Errorf("deleting what is not there: %v, want ErrNotFound", err)
	}

	secret := loginprovider.Secret{Ciphertext: "sealed", KeyID: "k1"}
	google := put(&agentsv1.LoginProvider{Name: "google"}, loginprovider.Secret{})
	if google.GetClientSecretSet() || google.GetSource() != agentsv1.LoginProviderSource_LOGIN_PROVIDER_SOURCE_ADMIN {
		t.Errorf("without a secret: %v", google)
	}
	github := put(&agentsv1.LoginProvider{
		Name: "github", Enabled: true, ClientId: "id", RedirectUrl: "https://b/callback", Scopes: []string{"a", "b"}, DisplayName: "Hub",
		// Derived, so these are ignored.
		Source: agentsv1.LoginProviderSource_LOGIN_PROVIDER_SOURCE_CONFIGURATION,
	}, secret)
	if !github.GetClientSecretSet() || github.GetUpdatedAt() == nil || github.GetDisplayName() != "Hub" || len(github.GetScopes()) != 2 {
		t.Errorf("Put = %v", github)
	}
	got := list()
	if len(got) != 2 || !proto.Equal(got[0].Provider, github) || got[0].Secret != secret || !proto.Equal(got[1].Provider, google) || got[1].Secret.Set() {
		t.Fatalf("List = %v, want %v with its secret and %v", got, github, google)
	}

	// The secret is replaced with the rest, also by none.
	put(&agentsv1.LoginProvider{Name: "github", ClientId: "other"}, loginprovider.Secret{})
	if got := list(); got[0].Provider.GetClientId() != "other" || got[0].Provider.GetEnabled() || got[0].Provider.GetDisplayName() != "" || got[0].Secret.Set() {
		t.Errorf("after replacing it: %v", got[0])
	}
	if err := repo.Delete(ctx, "github"); err != nil {
		t.Fatal(err)
	}
	if got := list(); len(got) != 1 || got[0].Provider.GetName() != "google" {
		t.Errorf("after deleting github: %v", got)
	}
}
