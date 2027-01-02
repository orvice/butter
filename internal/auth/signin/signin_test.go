package signin

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/config"
	authsettingmemory "go.orx.me/apps/butter/internal/repo/authsetting/memory"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	"go.orx.me/apps/butter/internal/repo/loginprovider"
	loginprovidermemory "go.orx.me/apps/butter/internal/repo/loginprovider/memory"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	unset         = agentsv1.LoginProviderSource_LOGIN_PROVIDER_SOURCE_UNSPECIFIED
	configuration = agentsv1.LoginProviderSource_LOGIN_PROVIDER_SOURCE_CONFIGURATION
	admin         = agentsv1.LoginProviderSource_LOGIN_PROVIDER_SOURCE_ADMIN
)

func fixture(t *testing.T, cfg config.AuthConfig) (*Settings, loginprovider.Repository) {
	t.Helper()
	s, providers := &Settings{}, loginprovidermemory.New()
	s.Configure(cfg)
	s.SetStores(authsettingmemory.New(), providers, secretbox.NewKeyring(cryptokeymemory.New()))
	return s, providers
}

// names are the providers that people can sign in through.
func names(t *testing.T, s *Settings) string {
	t.Helper()
	registry, err := s.Providers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if registry == nil {
		return ""
	}
	var out []string
	for _, p := range registry.List() {
		out = append(out, p.Name()+":"+p.AuthorizeURL("s"))
	}
	return strings.Join(out, " ")
}

func TestTheDashboardComesBeforeTheConfigurationFile(t *testing.T) {
	s, _ := fixture(t, config.AuthConfig{SessionTTL: 90 * time.Minute, OAuthSignupEmails: []string{"@File.example", "nonsense"}})
	check := func(what string, ttl time.Duration, file, dashboard bool) {
		t.Helper()
		if got, err := s.SessionTTL(t.Context()); err != nil || got != ttl {
			t.Errorf("%s: a sign-in lasts %v, %v, want %v", what, got, err, ttl)
		}
		for email, want := range map[string]bool{"ann@file.example": file, "ann@dashboard.example": dashboard, "nonsense": false} {
			if got, err := s.MaySignUp(t.Context(), []string{email}); err != nil || got != want {
				t.Errorf("%s: %s may sign up: %v, %v, want %v", what, email, got, err, want)
			}
		}
	}
	set := func(settings *agentsv1.AuthSettings) {
		t.Helper()
		if _, err := s.UpdateSettings(t.Context(), settings); err != nil {
			t.Fatal(err)
		}
	}
	ttl := int32(600)
	check("nothing set", 90*time.Minute, true, false)
	set(&agentsv1.AuthSettings{OauthSignup: &agentsv1.OAuthSignupList{Emails: []string{"@dashboard.example"}}})
	check("a list", 90*time.Minute, false, true)
	set(&agentsv1.AuthSettings{OauthSignup: &agentsv1.OAuthSignupList{}, SessionTtlSeconds: &ttl})
	check("an empty list and a time", 10*time.Minute, false, false)
	set(&agentsv1.AuthSettings{})
	check("reset", 90*time.Minute, true, false)

	defaults := s.Defaults()
	if got := defaults.GetOauthSignup().GetEmails(); !slices.Equal(got, []string{"@File.example"}) || defaults.GetSessionTtlSeconds() != 5400 {
		t.Errorf("Defaults = %v", defaults)
	}
}

func TestProviders(t *testing.T) {
	s, repo := fixture(t, config.AuthConfig{OAuthProviders: map[string]config.OAuthProviderConfig{
		"github": {ClientID: "file-id", ClientSecret: "file-secret", RedirectURL: "https://b/callback"},
		"gitlab": {ClientID: "x", ClientSecret: "x"}, // there is no such provider
	}})
	ctx := t.Context()
	put := func(p *agentsv1.LoginProvider, secret ...string) error {
		t.Helper()
		var value *string
		if len(secret) > 0 {
			value = &secret[0]
		}
		_, err := s.PutProvider(ctx, p, value)
		return err
	}
	// secret is what the provider would send as its client secret.
	secret := func(name string) string {
		t.Helper()
		stored, err := repo.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range stored {
			if entry.Provider.GetName() == name {
				entry.Provider.Enabled = true
				cfg, err := s.open(ctx, entry)
				if err != nil {
					t.Fatal(err)
				}
				if cfg.ClientSecret != "" && strings.Contains(entry.Secret.Ciphertext, cfg.ClientSecret) {
					t.Error("the secret is stored as it is")
				}
				return cfg.ClientSecret
			}
		}
		return ""
	}
	check := func(what string, github, google agentsv1.LoginProviderSource, clients ...string) {
		t.Helper()
		list, err := s.ListProviders(ctx)
		if err != nil || len(list) != 2 || list[0].GetName() != "github" || list[0].GetSource() != github || list[1].GetName() != "google" || list[1].GetSource() != google {
			t.Errorf("%s: ListProviders = %v, %v", what, list, err)
		}
		got := names(t, s)
		if strings.Count(got, "client_id=") != len(clients) {
			t.Errorf("%s: providers %q, want %v", what, got, clients)
		}
		for _, client := range clients {
			if !strings.Contains(got, "client_id="+client+"&") {
				t.Errorf("%s: no client %s in %q", what, client, got)
			}
		}
	}
	check("only the file", configuration, unset, "file-id")

	// The secret of the file is taken over, so that one can change only the rest.
	if err := put(&agentsv1.LoginProvider{Name: "github", Enabled: true, ClientId: "file-id", RedirectUrl: "https://c"}); err != nil {
		t.Fatal(err)
	}
	check("over the file", admin, unset, "file-id")
	if got := secret("github"); got != "file-secret" {
		t.Errorf("the secret of the file became %q", got)
	}
	if got := names(t, s); !strings.Contains(got, "redirect_uri=https%3A%2F%2Fc&") {
		t.Errorf("the redirect URL is still that of the file: %s", got)
	}

	// A secret is only good for its client.
	if err := put(&agentsv1.LoginProvider{Name: "github", Enabled: true, ClientId: "new-id"}); !errors.Is(err, ErrSecretRequired) {
		t.Errorf("another client with the old secret: %v, want ErrSecretRequired", err)
	}
	check("after the refusal", admin, unset, "file-id")
	if err := put(&agentsv1.LoginProvider{Name: "github", Enabled: true, ClientId: "new-id"}, "new-secret"); err != nil {
		t.Fatal(err)
	}
	if err := put(&agentsv1.LoginProvider{Name: "google", Enabled: true, ClientId: "g"}, "google-secret"); err != nil {
		t.Fatal(err)
	}
	check("both", admin, admin, "new-id", "g")

	// Turned off, it does not fall back to the file, and keeps its secret.
	if err := put(&agentsv1.LoginProvider{Name: "github", ClientId: "new-id"}); err != nil {
		t.Fatal(err)
	}
	check("turned off", admin, admin, "g")
	if got := secret("github"); got != "new-secret" {
		t.Errorf("turning it off made the secret %q", got)
	}

	if p, err := s.DeleteProvider(ctx, "github"); err != nil || p.GetSource() != configuration || p.GetClientId() != "file-id" {
		t.Errorf("DeleteProvider = %v, %v", p, err)
	}
	if _, err := s.DeleteProvider(ctx, "github"); !errors.Is(err, loginprovider.ErrNotFound) {
		t.Errorf("deleting it twice: %v, want ErrNotFound", err)
	}
	check("back to the file", configuration, admin, "file-id", "g")
}

// A secret that cannot be read keeps nobody from signing in another way, but a
// database that does not answer is no reason to believe that there is no list.
func TestProvidersWithTrouble(t *testing.T) {
	s, repo := fixture(t, config.AuthConfig{
		OAuthSignupEmails: []string{"*"},
		OAuthProviders:    map[string]config.OAuthProviderConfig{"google": {ClientID: "g", ClientSecret: "s"}},
	})
	if _, err := repo.Put(t.Context(), &agentsv1.LoginProvider{Name: "github", Enabled: true, ClientId: "id"}, loginprovider.Secret{Ciphertext: "x", KeyID: "gone"}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, s); !strings.HasPrefix(got, "google:") || strings.Contains(got, "github") {
		t.Errorf("with an unreadable secret of github: %q", got)
	}

	s.SetStores(down{}, downProviders{}, nil)
	if registry, err := s.Providers(t.Context()); err == nil {
		t.Errorf("Providers without a database = %v", registry.List())
	}
	if ok, err := s.MaySignUp(t.Context(), []string{"ann@example.com"}); ok || err == nil {
		t.Errorf("MaySignUp without a database = %v, %v", ok, err)
	}
	if _, err := s.SessionTTL(t.Context()); err == nil {
		t.Error("SessionTTL without a database gives no error")
	}
}

var errDown = errors.New("the database is down")

type down struct{}

func (down) Get(context.Context) (*agentsv1.AuthSettings, error) { return nil, errDown }
func (down) Put(context.Context, *agentsv1.AuthSettings) (*agentsv1.AuthSettings, error) {
	return nil, errDown
}

type downProviders struct{ loginprovider.Repository }

func (downProviders) List(context.Context) ([]loginprovider.Stored, error) { return nil, errDown }
