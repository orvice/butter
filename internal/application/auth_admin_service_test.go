package application

import (
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"

	"go.orx.me/apps/butter/internal/auth/signin"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/auth"
	authsettingmemory "go.orx.me/apps/butter/internal/repo/authsetting/memory"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	loginprovidermemory "go.orx.me/apps/butter/internal/repo/loginprovider/memory"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func newAuthAdmin() *AuthAdminServiceServer {
	settings := &signin.Settings{}
	settings.Configure(config.AuthConfig{
		OAuthSignupEmails: []string{"@file.example"},
		OAuthProviders:    map[string]config.OAuthProviderConfig{"github": {ClientID: "file-id", ClientSecret: "file-secret", RedirectURL: "http://intranet/callback"}},
	})
	settings.SetStores(authsettingmemory.New(), loginprovidermemory.New(), secretbox.NewKeyring(cryptokeymemory.New()))
	return NewAuthAdminServiceServer(settings)
}

func TestAuthAdmin_OnlyForGlobalAdmins(t *testing.T) {
	srv := newAuthAdmin()
	ctx := auth.WithAuthenticated(t.Context(), &agentsv1.User{Id: "bob", Role: "user"}, nil)
	secret := "x"
	_, get := srv.GetAuthSettings(ctx, connect.NewRequest(&agentsv1.GetAuthSettingsRequest{}))
	_, update := srv.UpdateAuthSettings(ctx, connect.NewRequest(&agentsv1.UpdateAuthSettingsRequest{Settings: &agentsv1.AuthSettings{}}))
	_, list := srv.ListLoginProviders(ctx, connect.NewRequest(&agentsv1.ListLoginProvidersRequest{}))
	_, put := srv.PutLoginProvider(ctx, connect.NewRequest(&agentsv1.PutLoginProviderRequest{Provider: &agentsv1.LoginProvider{Name: "google"}, ClientSecret: &secret}))
	_, del := srv.DeleteLoginProvider(ctx, connect.NewRequest(&agentsv1.DeleteLoginProviderRequest{Name: "github"}))
	for i, err := range []error{get, update, list, put, del} {
		if connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("call %d: %v, want permission_denied", i, err)
		}
	}
}

func TestAuthAdmin_Settings(t *testing.T) {
	srv, ctx := newAuthAdmin(), auth.WithAdmin(t.Context())
	update := func(settings *agentsv1.AuthSettings) (*agentsv1.UpdateAuthSettingsResponse, error) {
		res, err := srv.UpdateAuthSettings(ctx, connect.NewRequest(&agentsv1.UpdateAuthSettingsRequest{Settings: settings}))
		if err != nil {
			return nil, err
		}
		return res.Msg, nil
	}
	emails := func(entries ...string) *agentsv1.AuthSettings {
		return &agentsv1.AuthSettings{OauthSignup: &agentsv1.OAuthSignupList{Emails: entries}}
	}
	ttl := func(seconds int32) *agentsv1.AuthSettings { return &agentsv1.AuthSettings{SessionTtlSeconds: &seconds} }

	got, err := update(emails(" Ann@Example.com ", "@example.com", "ann@example.com"))
	if err != nil || !slices.Equal(got.GetSettings().GetOauthSignup().GetEmails(), []string{"ann@example.com", "@example.com"}) {
		t.Errorf("a list: %v, %v", got, err)
	}
	if !slices.Equal(got.GetDefaults().GetOauthSignup().GetEmails(), []string{"@file.example"}) || got.GetDefaults().GetSessionTtlSeconds() != 7*24*3600 {
		t.Errorf("defaults: %v", got.GetDefaults())
	}
	for name, settings := range map[string]*agentsv1.AuthSettings{
		"no settings": nil, "no address": emails("@example.com", "example.com"), "an empty entry": emails(""),
		"two addresses in one": emails("a@example.com b@example.com"), "too short": ttl(299), "negative": ttl(-1), "too long": ttl(31536001),
	} {
		if _, err := update(settings); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v, want invalid_argument", name, err)
		}
	}
	res, err := srv.GetAuthSettings(ctx, connect.NewRequest(&agentsv1.GetAuthSettingsRequest{}))
	if err != nil || len(res.Msg.GetSettings().GetOauthSignup().GetEmails()) != 2 {
		t.Errorf("after the refusals: %v, %v", res, err)
	}
	for _, seconds := range []int32{300, 31536000} {
		if got, err := update(ttl(seconds)); err != nil || got.GetSettings().GetSessionTtlSeconds() != seconds || got.GetSettings().GetOauthSignup() != nil {
			t.Errorf("%d seconds: %v, %v", seconds, got, err)
		}
	}
}

func TestAuthAdmin_LoginProviders(t *testing.T) {
	srv, ctx := newAuthAdmin(), auth.WithAdmin(t.Context())
	put := func(p *agentsv1.LoginProvider, secret ...string) (*agentsv1.LoginProvider, error) {
		req := &agentsv1.PutLoginProviderRequest{Provider: p}
		if len(secret) > 0 {
			req.ClientSecret = &secret[0]
		}
		res, err := srv.PutLoginProvider(ctx, connect.NewRequest(req))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetProvider(), nil
	}
	github := func(change func(*agentsv1.LoginProvider)) *agentsv1.LoginProvider {
		p := &agentsv1.LoginProvider{Name: "github", Enabled: true, ClientId: "id", RedirectUrl: "https://b.example/auth/oauth/callback/github"}
		change(p)
		return p
	}
	same := func(*agentsv1.LoginProvider) {}

	got, err := put(github(func(p *agentsv1.LoginProvider) {
		p.ClientId, p.DisplayName, p.Scopes = " id ", " Hub ", []string{"read:user user:email", ""}
	}), " s3cret ")
	if err != nil || got.GetClientId() != "id" || got.GetDisplayName() != "Hub" || !slices.Equal(got.GetScopes(), []string{"read:user", "user:email"}) || !got.GetClientSecretSet() {
		t.Errorf("PutLoginProvider = %v, %v", got, err)
	}
	for name, tc := range map[string]struct {
		change func(*agentsv1.LoginProvider)
		secret []string
	}{
		"no name":                    {func(p *agentsv1.LoginProvider) { p.Name = " " }, []string{"s"}},
		"another provider":           {func(p *agentsv1.LoginProvider) { p.Name = "gitlab" }, []string{"s"}},
		"no client":                  {func(p *agentsv1.LoginProvider) { p.ClientId = "" }, []string{"s"}},
		"an empty secret":            {same, []string{" "}},
		"no secret for a new client": {func(p *agentsv1.LoginProvider) { p.ClientId = "id2" }, nil},
		"no redirect URL":            {func(p *agentsv1.LoginProvider) { p.RedirectUrl = "" }, nil},
		"a path":                     {func(p *agentsv1.LoginProvider) { p.RedirectUrl = "/auth/oauth/callback/github" }, nil},
		"plain http":                 {func(p *agentsv1.LoginProvider) { p.RedirectUrl = "http://b.example/callback" }, nil},
		"another scheme":             {func(p *agentsv1.LoginProvider) { p.RedirectUrl = "javascript://localhost/%0aalert(1)" }, nil},
		"a user in the URL":          {func(p *agentsv1.LoginProvider) { p.RedirectUrl = "https://b.example@evil.example/" }, nil},
		"a fragment":                 {func(p *agentsv1.LoginProvider) { p.RedirectUrl = "https://b.example/#" }, nil},
		"a bad URL though disabled":  {func(p *agentsv1.LoginProvider) { p.Enabled, p.RedirectUrl = false, "nonsense" }, nil},
	} {
		if p, err := put(github(tc.change), tc.secret...); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v, %v, want invalid_argument", name, p, err)
		}
	}
	for name, p := range map[string]*agentsv1.LoginProvider{
		"the same again": github(same), "on localhost": github(func(p *agentsv1.LoginProvider) { p.RedirectUrl = "http://localhost:5173/callback" }),
		"only a name, disabled": {Name: "google"},
	} {
		if _, err := put(p); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	list, err := srv.ListLoginProviders(ctx, connect.NewRequest(&agentsv1.ListLoginProvidersRequest{}))
	if err != nil || len(list.Msg.GetProviders()) != 2 {
		t.Fatalf("ListLoginProviders = %v, %v", list, err)
	}
	if text := protojson.Format(list.Msg); strings.Contains(text, "s3cret") {
		t.Errorf("the secret is in %s", text)
	}
	del, err := srv.DeleteLoginProvider(ctx, connect.NewRequest(&agentsv1.DeleteLoginProviderRequest{Name: "github"}))
	if err != nil || del.Msg.GetProvider().GetClientId() != "file-id" || strings.Contains(protojson.Format(del.Msg), "file-secret") {
		t.Errorf("DeleteLoginProvider = %v, %v", del, err)
	}
	if _, err := srv.DeleteLoginProvider(ctx, connect.NewRequest(&agentsv1.DeleteLoginProviderRequest{Name: "github"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("deleting it twice: %v, want not_found", err)
	}
}
