// Package signin knows how people may sign in to this deployment: how long a
// sign-in lasts, which OAuth providers there are, and who may create an account
// through them (ADR-0025).
//
// What a global admin set in the dashboard comes first. Where they set nothing,
// the `auth` section of the configuration file applies. Settings asks the
// database every time, so a change holds from the next sign-in on, at every Pod.
package signin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"butterfly.orx.me/core/log"

	"go.orx.me/apps/butter/internal/auth/provider"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/authsetting"
	"go.orx.me/apps/butter/internal/repo/loginprovider"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// ErrSecretRequired means that a provider cannot be enabled because there is no
// client secret for its client_id.
var ErrSecretRequired = errors.New("the client secret is missing")

// Settings puts the two sources together. The zero value knows neither: nobody
// can sign in through a provider, and a sign-in lasts for the default time.
type Settings struct {
	config    config.AuthConfig
	settings  authsetting.Repository
	providers loginprovider.Repository
	keyring   *secretbox.Keyring
}

// Configure takes over what the configuration file says. It warns of what cannot
// be right, which is then ignored.
func (s *Settings) Configure(cfg config.AuthConfig) {
	logger := log.FromContext(context.Background())
	for _, entry := range cfg.OAuthSignupEmails {
		if !config.ValidOAuthSignupEmail(entry) {
			logger.Warn("ignoring invalid auth.oauth_signup_emails entry", "entry", entry)
		}
	}
	for name := range cfg.OAuthProviders {
		if !slices.Contains(provider.Names(), name) {
			logger.Warn("ignoring unknown provider in auth.oauth_providers", "provider", name)
		}
	}
	s.config = cfg
}

// SetStores sets where the settings of the dashboard are. Until then only the
// configuration file counts.
func (s *Settings) SetStores(settings authsetting.Repository, providers loginprovider.Repository, keyring *secretbox.Keyring) {
	s.settings, s.providers, s.keyring = settings, providers, keyring
}

// Stored returns what was set in the dashboard. What was not is unset.
func (s *Settings) Stored(ctx context.Context) (*agentsv1.AuthSettings, error) {
	if s.settings == nil {
		return &agentsv1.AuthSettings{}, nil
	}
	return s.settings.Get(ctx)
}

// Defaults returns what applies where Stored has nothing.
func (s *Settings) Defaults() *agentsv1.AuthSettings {
	ttl := int32(min(s.config.EffectiveSessionTTL()/time.Second, math.MaxInt32))
	return &agentsv1.AuthSettings{
		OauthSignup:       &agentsv1.OAuthSignupList{Emails: slices.DeleteFunc(slices.Clone(s.config.OAuthSignupEmails), invalid)},
		SessionTtlSeconds: &ttl,
	}
}

func invalid(entry string) bool { return !config.ValidOAuthSignupEmail(entry) }

// SessionTTL returns how long a sign-in lasts.
func (s *Settings) SessionTTL(ctx context.Context) (time.Duration, error) {
	stored, err := s.Stored(ctx)
	if err != nil {
		return 0, err
	}
	if stored.SessionTtlSeconds != nil {
		return time.Duration(stored.GetSessionTtlSeconds()) * time.Second, nil
	}
	return s.config.EffectiveSessionTTL(), nil
}

// MaySignUp reports whether the owner of the addresses, which an OAuth provider
// has verified, may create an account.
func (s *Settings) MaySignUp(ctx context.Context, verified []string) (bool, error) {
	stored, err := s.Stored(ctx)
	if err != nil {
		return false, err
	}
	allowed := s.config.OAuthSignupEmails
	if stored.GetOauthSignup() != nil {
		allowed = stored.GetOauthSignup().GetEmails()
	}
	return allows(allowed, verified), nil
}

// allows reports whether one of the entries, as in auth.oauth_signup_emails,
// matches one of the addresses.
func allows(entries, verified []string) bool {
	for _, entry := range entries {
		if invalid(entry) {
			continue
		}
		if entry == "*" {
			return true
		}
		for _, email := range verified {
			at := strings.LastIndexByte(email, '@')
			if at > 0 && (strings.EqualFold(entry, email) || strings.EqualFold(entry, email[at:])) {
				return true
			}
		}
	}
	return false
}

// Providers returns the providers that people can sign in through, or nil if
// there are none. One whose secret can no longer be read is left out: the others
// still have to work.
func (s *Settings) Providers(ctx context.Context) (*provider.Registry, error) {
	stored, err := s.storedProviders(ctx)
	if err != nil {
		return nil, err
	}
	var registry *provider.Registry
	for _, name := range provider.Names() {
		cfg := s.config.OAuthProviders[name]
		if entry, ok := stored[name]; ok {
			if cfg, err = s.open(ctx, entry); errors.Is(err, secretbox.ErrUnreadable) {
				log.FromContext(ctx).Error("nobody can sign in through this provider until its client secret is entered again", "provider", name, "err", err)
				continue
			} else if err != nil {
				return nil, err
			}
		}
		if p := provider.New(name, cfg); p != nil {
			if registry == nil {
				registry = provider.NewRegistry()
			}
			registry.Register(p)
		}
	}
	return registry, nil
}

// open returns a stored entry as the configuration file would have it. Without
// credentials, as it is returned for one that is not enabled, it is no provider.
func (s *Settings) open(ctx context.Context, entry loginprovider.Stored) (config.OAuthProviderConfig, error) {
	p := entry.Provider
	if !p.GetEnabled() || !entry.Secret.Set() {
		return config.OAuthProviderConfig{}, nil
	}
	secret, err := s.keyring.Decrypt(ctx, entry.Secret.Ciphertext, entry.Secret.KeyID)
	if err != nil {
		return config.OAuthProviderConfig{}, fmt.Errorf("client secret of %s: %w", p.GetName(), err)
	}
	return config.OAuthProviderConfig{
		ClientID: p.GetClientId(), ClientSecret: string(secret), RedirectURL: p.GetRedirectUrl(),
		Scopes: p.GetScopes(), DisplayName: p.GetDisplayName(),
	}, nil
}

func (s *Settings) storedProviders(ctx context.Context) (map[string]loginprovider.Stored, error) {
	if s.providers == nil {
		return nil, nil
	}
	list, err := s.providers.List(ctx)
	if err != nil {
		return nil, err
	}
	entries := make(map[string]loginprovider.Stored, len(list))
	for _, entry := range list {
		entries[entry.Provider.GetName()] = entry
	}
	return entries, nil
}

// ListProviders returns all providers there can be, for an admin to see: each as
// it is stored, or as the configuration file has it, or with only a name.
func (s *Settings) ListProviders(ctx context.Context) ([]*agentsv1.LoginProvider, error) {
	stored, err := s.storedProviders(ctx)
	if err != nil {
		return nil, err
	}
	var out []*agentsv1.LoginProvider
	for _, name := range provider.Names() {
		if entry, ok := stored[name]; ok {
			out = append(out, entry.Provider)
		} else {
			out = append(out, s.configured(name))
		}
	}
	return out, nil
}

// configured returns a provider as the configuration file has it.
func (s *Settings) configured(name string) *agentsv1.LoginProvider {
	cfg := s.config.OAuthProviders[name]
	if cfg.ClientID == "" && cfg.ClientSecret == "" {
		return &agentsv1.LoginProvider{Name: name}
	}
	return &agentsv1.LoginProvider{
		Name: name, Enabled: cfg.Enabled(), ClientId: cfg.ClientID, RedirectUrl: cfg.RedirectURL, Scopes: cfg.Scopes,
		DisplayName: cfg.DisplayName, ClientSecretSet: cfg.ClientSecret != "",
		Source: agentsv1.LoginProviderSource_LOGIN_PROVIDER_SOURCE_CONFIGURATION,
	}
}

// PutProvider stores p in place of what the configuration file has. Without a
// secret, the one that is in use stays if it is for the same client_id. It is
// taken over from the configuration file, too, so that the entry is complete.
func (s *Settings) PutProvider(ctx context.Context, p *agentsv1.LoginProvider, secret *string) (*agentsv1.LoginProvider, error) {
	stored, err := s.storedProviders(ctx)
	if err != nil {
		return nil, err
	}
	var sealed loginprovider.Secret
	if secret == nil {
		if entry, ok := stored[p.GetName()]; ok {
			if entry.Provider.GetClientId() == p.GetClientId() {
				sealed = entry.Secret
			}
		} else if cfg := s.config.OAuthProviders[p.GetName()]; cfg.ClientSecret != "" && cfg.ClientID == p.GetClientId() {
			secret = &cfg.ClientSecret
		}
	}
	if secret != nil {
		ciphertext, keyID, err := s.keyring.Encrypt(ctx, []byte(*secret))
		if err != nil {
			return nil, fmt.Errorf("seal the client secret of %s: %w", p.GetName(), err)
		}
		sealed = loginprovider.Secret{Ciphertext: ciphertext, KeyID: keyID}
	}
	if p.GetEnabled() && !sealed.Set() {
		return nil, ErrSecretRequired
	}
	return s.providers.Put(ctx, p, sealed)
}

// DeleteProvider goes back to what the configuration file has, and returns that.
// It returns loginprovider.ErrNotFound if nothing else was stored.
func (s *Settings) DeleteProvider(ctx context.Context, name string) (*agentsv1.LoginProvider, error) {
	if err := s.providers.Delete(ctx, name); err != nil {
		return nil, err
	}
	return s.configured(name), nil
}

// UpdateSettings replaces what Stored returns.
func (s *Settings) UpdateSettings(ctx context.Context, settings *agentsv1.AuthSettings) (*agentsv1.AuthSettings, error) {
	return s.settings.Put(ctx, settings)
}

// Ready reports whether there is somewhere to store settings.
func (s *Settings) Ready() bool { return s.settings != nil && s.providers != nil }

// Static is a fixed answer to the same questions, for tests and tools.
type Static struct {
	TTL          time.Duration
	SignupEmails []string
	Registry     *provider.Registry
}

func (s *Static) SessionTTL(context.Context) (time.Duration, error) { return s.TTL, nil }

func (s *Static) MaySignUp(_ context.Context, verified []string) (bool, error) {
	return allows(s.SignupEmails, verified), nil
}

func (s *Static) Providers(context.Context) (*provider.Registry, error) { return s.Registry, nil }
