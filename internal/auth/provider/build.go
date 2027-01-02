package provider

import "go.orx.me/apps/butter/internal/config"

// Names returns the providers that New knows, in the order to show them in. Add
// new ones there and to New, and create a file for them in this package.
func Names() []string { return []string{"github", "google"} }

// New builds the named provider. It returns nil if there is no such provider or
// if its credentials are missing.
func New(name string, cfg config.OAuthProviderConfig) Provider {
	if !cfg.Enabled() {
		return nil
	}
	switch name {
	case "github":
		return NewGitHub(GitHubConfig{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.RedirectURL,
			Scopes:       cfg.Scopes,
			DisplayName:  cfg.DisplayName,
		})
	case "google":
		return NewGoogle(GoogleConfig{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.RedirectURL,
			Scopes:       cfg.Scopes,
			DisplayName:  cfg.DisplayName,
		})
	default:
		return nil
	}
}
