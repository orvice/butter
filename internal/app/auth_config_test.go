package app

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/auth"
	authmemory "go.orx.me/apps/butter/internal/repo/auth/memory"
	authsettingmemory "go.orx.me/apps/butter/internal/repo/authsetting/memory"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	loginprovidermemory "go.orx.me/apps/butter/internal/repo/loginprovider/memory"
	oauthstatememory "go.orx.me/apps/butter/internal/repo/oauthstate/memory"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// github answers for GitHub, at its real addresses. It knows one client, whose
// authorization codes are the address of who signs in.
type github struct{ clientID, secret string }

func (g github) RoundTrip(req *http.Request) (*http.Response, error) {
	answer := func(status int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}
	email := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	switch req.URL.Host + req.URL.Path {
	case "github.com/login/oauth/access_token":
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		form, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, err
		}
		if form.Get("client_id") != g.clientID || form.Get("client_secret") != g.secret {
			return answer(http.StatusOK, `{"error":"incorrect_client_credentials"}`)
		}
		return answer(http.StatusOK, `{"access_token":"`+form.Get("code")+`","token_type":"bearer"}`)
	case "api.github.com/user":
		id := "1"
		if email == "eve@evil.test" {
			id = "2"
		}
		return answer(http.StatusOK, `{"id":`+id+`,"login":"user`+id+`"}`)
	case "api.github.com/user/emails":
		return answer(http.StatusOK, `[{"email":"`+email+`","verified":true,"primary":true}]`)
	}
	return answer(http.StatusNotFound, `{}`)
}

type signIns struct {
	auth.UserRepository
	auth.SessionRepository
}

func (signIns) CreateSession(context.Context, *auth.Session) error { return nil }

// As in main, the routes exist before the configuration is loaded. Two processes
// share their stores: what an admin changes at one holds at the other, too.
func TestSignInSettings(t *testing.T) {
	before := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = before })

	result := &BootstrapResult{
		AuthRepo: signIns{UserRepository: authmemory.New()}, OAuthStateRepo: oauthstatememory.New(),
		AuthSettingRepo: authsettingmemory.New(), LoginProviderRepo: loginprovidermemory.New(), CryptoKeyRepo: cryptokeymemory.New(),
	}
	start := func() *Handlers {
		cfg := &config.AppConfig{}
		_, handlers := SetupRoutes(cfg, daemon.NewRegistry())
		cfg.StorageBackend = "memory"
		cfg.Outbound.Allow = []string{"127.0.0.1"} // for the other tests of this process
		cfg.Auth = config.AuthConfig{
			SessionTTL: time.Hour, OAuthSignupEmails: []string{"@example.com"},
			OAuthProviders: map[string]config.OAuthProviderConfig{"github": {ClientID: "file-id", ClientSecret: "file-secret", RedirectURL: "https://b.example/callback"}},
		}
		if err := handlers.SeedConfig(t.Context(), cfg); err != nil {
			t.Fatal(err)
		}
		handlers.Wire(result)
		return handlers
	}
	first, second := start(), start()
	admin, ctx := application.NewAuthAdminServiceServer(first.signIn), auth.WithAdmin(t.Context())

	// signIn signs in at the second process and returns how long that lasts.
	signIn := func(email string) (time.Duration, connect.Code) {
		t.Helper()
		begin, err := second.authSvcServer.BeginOAuthFlow(t.Context(), connect.NewRequest(&agentsv1.BeginOAuthFlowRequest{Provider: "github"}))
		if err != nil {
			return 0, connect.CodeOf(err)
		}
		res, err := second.authSvcServer.CompleteOAuthFlow(t.Context(), connect.NewRequest(&agentsv1.CompleteOAuthFlowRequest{
			Provider: "github", Code: email, State: begin.Msg.GetState(),
		}))
		if err != nil {
			return 0, connect.CodeOf(err)
		}
		return time.Until(res.Msg.GetExpiresAt().AsTime()).Round(time.Minute), 0
	}
	check := func(what, email string, lasts time.Duration, code connect.Code) {
		t.Helper()
		if gotLasts, gotCode := signIn(email); gotLasts != lasts || gotCode != code {
			t.Errorf("%s: %s signs in for %v with code %v, want %v, %v", what, email, gotLasts, gotCode, lasts, code)
		}
	}
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	http.DefaultTransport = github{"file-id", "file-secret"}
	check("the file", "eve@evil.test", 0, connect.CodePermissionDenied)
	check("the file", "ann@example.com", time.Hour, 0)

	ttl, secret := int32(600), "new-secret"
	must(admin.UpdateAuthSettings(ctx, connect.NewRequest(&agentsv1.UpdateAuthSettingsRequest{Settings: &agentsv1.AuthSettings{
		OauthSignup: &agentsv1.OAuthSignupList{Emails: []string{"eve@evil.test"}}, SessionTtlSeconds: &ttl,
	}})))
	check("another list", "eve@evil.test", 10*time.Minute, 0)
	check("another list, for who has an account", "ann@example.com", 10*time.Minute, 0)

	must(admin.PutLoginProvider(ctx, connect.NewRequest(&agentsv1.PutLoginProviderRequest{
		Provider: &agentsv1.LoginProvider{Name: "github", Enabled: true, ClientId: "new-id", RedirectUrl: "https://b.example/callback"}, ClientSecret: &secret,
	})))
	check("another client that GitHub does not know", "ann@example.com", 0, connect.CodeUnauthenticated)
	http.DefaultTransport = github{"new-id", "new-secret"}
	check("another client", "ann@example.com", 10*time.Minute, 0)

	must(admin.PutLoginProvider(ctx, connect.NewRequest(&agentsv1.PutLoginProviderRequest{Provider: &agentsv1.LoginProvider{Name: "github", ClientId: "new-id"}})))
	check("turned off", "ann@example.com", 0, connect.CodeFailedPrecondition)
}
