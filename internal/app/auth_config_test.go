package app

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/auth/provider"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/auth"
	authmemory "go.orx.me/apps/butter/internal/repo/auth/memory"
	oauthstatememory "go.orx.me/apps/butter/internal/repo/oauthstate/memory"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// anyCode signs in whoever the authorization code names.
type anyCode struct{}

func (anyCode) Name() string               { return "github" }
func (anyCode) DisplayName() string        { return "GitHub" }
func (anyCode) AuthorizeURL(string) string { return "https://github.test" }
func (anyCode) Exchange(_ context.Context, code string) (*provider.Claims, error) {
	return &provider.Claims{ExternalID: code, Login: code, VerifiedEmails: []string{code}}, nil
}

type signIns struct {
	auth.UserRepository
	auth.SessionRepository
}

func (signIns) EnsureIndexes(context.Context) error                { return nil }
func (signIns) CreateSession(context.Context, *auth.Session) error { return nil }

// As in main, the routes exist before the configuration is loaded.
func TestOAuthSignupEmailsLoadedAfterTheRoutes(t *testing.T) {
	cfg := &config.AppConfig{}
	_, handlers := SetupRoutes(cfg, daemon.NewRegistry())
	cfg.StorageBackend = "memory"
	cfg.Outbound.Allow = []string{"127.0.0.1"} // for the other tests of this process
	cfg.Auth.OAuthSignupEmails = []string{"@example.com"}
	if err := handlers.SeedConfig(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	providers := provider.NewRegistry()
	providers.Register(anyCode{})
	handlers.Wire(&BootstrapResult{
		AuthRepo: signIns{UserRepository: authmemory.New()}, OAuthStateRepo: oauthstatememory.New(), OAuthProviders: providers,
	})

	for email, want := range map[string]connect.Code{"ann@example.com": 0, "eve@evil.test": connect.CodePermissionDenied} {
		begin, err := handlers.authSvcServer.BeginOAuthFlow(t.Context(), connect.NewRequest(&agentsv1.BeginOAuthFlowRequest{Provider: "github"}))
		if err != nil {
			t.Fatal(err)
		}
		_, err = handlers.authSvcServer.CompleteOAuthFlow(t.Context(), connect.NewRequest(&agentsv1.CompleteOAuthFlowRequest{
			Provider: "github", Code: email, State: begin.Msg.GetState(),
		}))
		if (want == 0) != (err == nil) || err != nil && connect.CodeOf(err) != want {
			t.Errorf("%s signing up: %v", email, err)
		}
	}
}
