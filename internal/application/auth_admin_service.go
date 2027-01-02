package application

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/auth/provider"
	"go.orx.me/apps/butter/internal/auth/signin"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/loginprovider"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// The shortest and the longest time a sign-in can be set to last, in seconds.
const (
	minSessionTTLSeconds = 5 * 60
	maxSessionTTLSeconds = 365 * 24 * 60 * 60
)

// AuthAdminServiceServer implements agentsv1connect.AuthAdminServiceHandler
// (ADR-0024): how people sign in to the deployment, for global admins only.
type AuthAdminServiceServer struct {
	settings *signin.Settings
}

func NewAuthAdminServiceServer(settings *signin.Settings) *AuthAdminServiceServer {
	return &AuthAdminServiceServer{settings: settings}
}

func (s *AuthAdminServiceServer) requireAdmin(ctx context.Context) error {
	if !auth.IsAdmin(ctx) {
		return connect.NewError(connect.CodePermissionDenied, errors.New("admin role required"))
	}
	if !s.settings.Ready() {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("auth settings repository not configured"))
	}
	return nil
}

// auditSignIn logs a change with who made it, which is empty for the root token.
func auditSignIn(ctx context.Context, event string, args ...any) {
	user, _ := auth.UserFromContext(ctx)
	log.FromContext(ctx).Info("sign-in settings changed", append([]any{"audit", event, "user_id", user.GetId()}, args...)...)
}

func (s *AuthAdminServiceServer) GetAuthSettings(ctx context.Context, _ *connect.Request[agentsv1.GetAuthSettingsRequest]) (*connect.Response[agentsv1.GetAuthSettingsResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	stored, err := s.settings.Stored(ctx)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.GetAuthSettingsResponse{Settings: stored, Defaults: s.settings.Defaults()}), nil
}

func (s *AuthAdminServiceServer) UpdateAuthSettings(ctx context.Context, req *connect.Request[agentsv1.UpdateAuthSettingsRequest]) (*connect.Response[agentsv1.UpdateAuthSettingsResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	in := req.Msg.GetSettings()
	if in == nil {
		// Otherwise a client that gets the name of the field wrong would reset all.
		return nil, connectx.RequiredArgument("settings")
	}
	settings := &agentsv1.AuthSettings{}
	if in.GetOauthSignup() != nil {
		emails, err := signupEmails(in.GetOauthSignup().GetEmails())
		if err != nil {
			return nil, err
		}
		settings.OauthSignup = &agentsv1.OAuthSignupList{Emails: emails}
	}
	if in.SessionTtlSeconds != nil {
		ttl := in.GetSessionTtlSeconds()
		if ttl < minSessionTTLSeconds || ttl > maxSessionTTLSeconds {
			return nil, connectx.InvalidArgument("settings.session_ttl_seconds", "must be from 300 (5 minutes) to 31536000 (365 days)")
		}
		settings.SessionTtlSeconds = &ttl
	}
	stored, err := s.settings.UpdateSettings(ctx, settings)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	auditSignIn(ctx, "auth_settings_update",
		"oauth_signup_set", stored.GetOauthSignup() != nil, "oauth_signup_entries", len(stored.GetOauthSignup().GetEmails()),
		"oauth_signup_anyone", slices.Contains(stored.GetOauthSignup().GetEmails(), "*"), "session_ttl_seconds", stored.GetSessionTtlSeconds())
	return connect.NewResponse(&agentsv1.UpdateAuthSettingsResponse{Settings: stored, Defaults: s.settings.Defaults()}), nil
}

// signupEmails checks the entries of a sign-up list and returns them in lower
// case, each once.
func signupEmails(entries []string) ([]string, error) {
	var out []string
	for _, entry := range entries {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if !config.ValidOAuthSignupEmail(entry) {
			return nil, connectx.InvalidArgument("settings.oauth_signup.emails",
				`has an entry that is no address ("ann@example.com"), domain ("@example.com") or "*": "`+entry+`"`)
		}
		if !slices.Contains(out, entry) {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (s *AuthAdminServiceServer) ListLoginProviders(ctx context.Context, _ *connect.Request[agentsv1.ListLoginProvidersRequest]) (*connect.Response[agentsv1.ListLoginProvidersResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	providers, err := s.settings.ListProviders(ctx)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.ListLoginProvidersResponse{Providers: providers}), nil
}

func (s *AuthAdminServiceServer) PutLoginProvider(ctx context.Context, req *connect.Request[agentsv1.PutLoginProviderRequest]) (*connect.Response[agentsv1.PutLoginProviderResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	in := req.Msg.GetProvider()
	p := &agentsv1.LoginProvider{
		Name:        strings.TrimSpace(in.GetName()),
		Enabled:     in.GetEnabled(),
		ClientId:    strings.TrimSpace(in.GetClientId()),
		RedirectUrl: strings.TrimSpace(in.GetRedirectUrl()),
		DisplayName: strings.TrimSpace(in.GetDisplayName()),
	}
	if p.Name == "" {
		return nil, connectx.RequiredArgument("provider.name")
	}
	if !slices.Contains(provider.Names(), p.Name) {
		return nil, connectx.InvalidArgument("provider.name", "must be one of "+strings.Join(provider.Names(), ", "))
	}
	for _, scope := range in.GetScopes() {
		p.Scopes = append(p.Scopes, strings.Fields(scope)...)
	}
	// What is not enabled need not be complete.
	if p.Enabled && p.ClientId == "" {
		return nil, connectx.RequiredArgument("provider.client_id")
	}
	if p.Enabled || p.RedirectUrl != "" {
		if err := validateLoginRedirectURL(p.RedirectUrl); err != nil {
			return nil, err
		}
	}
	secret := req.Msg.ClientSecret
	if secret != nil {
		trimmed := strings.TrimSpace(*secret)
		if trimmed == "" {
			return nil, connectx.InvalidArgument("client_secret", "must not be empty; leave it out to keep the one in use")
		}
		secret = &trimmed
	}
	stored, err := s.settings.PutProvider(ctx, p, secret)
	if errors.Is(err, signin.ErrSecretRequired) {
		return nil, connectx.InvalidArgument("client_secret", "is required: there is none for this client_id")
	}
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	auditSignIn(ctx, "login_provider_put", "provider", stored.GetName(), "enabled", stored.GetEnabled(), "client_id", stored.GetClientId(),
		"redirect_url", stored.GetRedirectUrl(), "client_secret_changed", secret != nil)
	return connect.NewResponse(&agentsv1.PutLoginProviderResponse{Provider: stored}), nil
}

// validateLoginRedirectURL accepts the address of a page that a browser may be
// sent to with an authorization code.
func validateLoginRedirectURL(raw string) error {
	if raw == "" {
		return connectx.RequiredArgument("provider.redirect_url")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || strings.Contains(raw, "#") {
		return connectx.InvalidArgument("provider.redirect_url", "must be an absolute URL, e.g. https://butter.example.com/auth/oauth/callback/github")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !isLoopbackHost(u.Hostname())) {
		return connectx.InvalidArgument("provider.redirect_url", "must use https (plain http is only accepted for localhost)")
	}
	return nil
}

func (s *AuthAdminServiceServer) DeleteLoginProvider(ctx context.Context, req *connect.Request[agentsv1.DeleteLoginProviderRequest]) (*connect.Response[agentsv1.DeleteLoginProviderResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Msg.GetName())
	if name == "" {
		return nil, connectx.RequiredArgument("name")
	}
	configured, err := s.settings.DeleteProvider(ctx, name)
	if errors.Is(err, loginprovider.ErrNotFound) {
		return nil, connectx.NotFound("this login provider is not set up here")
	}
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	auditSignIn(ctx, "login_provider_delete", "provider", name)
	return connect.NewResponse(&agentsv1.DeleteLoginProviderResponse{Provider: configured}), nil
}
