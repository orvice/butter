// Package publicurl knows where this deployment is reached from outside: the
// addresses that Telegram, Linear, Plane, Git hosts and authorization servers
// call back to, and that of the dashboard (ADR-0025).
//
// For each purpose the first address counts that there is: the one of that
// platform alone, the one that a global admin set for the whole deployment, the
// one of the configuration file. URLs asks the database every time, so a change
// holds from the next use on, at every Pod. An address is an origin without a
// slash at its end, and "" if there is none.
package publicurl

import (
	"context"
	"fmt"
	"strings"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/deploymentsetting"
	"go.orx.me/apps/butter/internal/repo/linearsetting"
	"go.orx.me/apps/butter/internal/repo/planesetting"
	"go.orx.me/apps/butter/internal/repo/telegramsetting"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	telegram    = agentsv1.PublicAddressUse_PUBLIC_ADDRESS_USE_TELEGRAM
	linear      = agentsv1.PublicAddressUse_PUBLIC_ADDRESS_USE_LINEAR
	plane       = agentsv1.PublicAddressUse_PUBLIC_ADDRESS_USE_PLANE
	mcpOAuth    = agentsv1.PublicAddressUse_PUBLIC_ADDRESS_USE_MCP_OAUTH
	gitWebhooks = agentsv1.PublicAddressUse_PUBLIC_ADDRESS_USE_GIT_WEBHOOKS
	dashboard   = agentsv1.PublicAddressUse_PUBLIC_ADDRESS_USE_DASHBOARD
)

// Lookup returns one of the addresses. Ask it at every use and do not keep the
// answer: a global admin can change it at any time.
type Lookup func(ctx context.Context) (string, error)

// Fixed always returns url, for tests and tools.
func Fixed(url string) Lookup {
	return func(context.Context) (string, error) { return url, nil }
}

// Stores are where the settings of the dashboard are. One that is nil has none.
type Stores struct {
	Deployment deploymentsetting.Repository
	Telegram   telegramsetting.Repository
	Linear     linearsetting.Repository
	Plane      planesetting.Repository
}

// URLs puts the sources together. The zero value knows none.
type URLs struct {
	stores Stores
	file   map[agentsv1.PublicAddressUse]string
}

// New returns URLs that know only the settings of the dashboard.
func New(stores Stores) *URLs { return &URLs{stores: stores} }

// Configure takes over what the configuration file says.
func (u *URLs) Configure(cfg *config.AppConfig) {
	// Telegram, Linear and Plane are missing: the file has nothing for them, and
	// with an address meant for something else they would start to register it.
	u.file = map[agentsv1.PublicAddressUse]string{
		mcpOAuth:    clean(cfg.MCPOAuth.CallbackBaseURL),
		gitWebhooks: clean(cfg.Git.WebhookBaseURL),
		dashboard:   clean(cfg.MCPOAuth.DashboardBaseURL),
	}
}

// SetStores sets where the settings of the dashboard are. Until then only the
// configuration file counts.
func (u *URLs) SetStores(stores Stores) { u.stores = stores }

func clean(address string) string { return strings.TrimRight(strings.TrimSpace(address), "/") }

// Telegram returns where Telegram delivers updates.
func (u *URLs) Telegram(ctx context.Context) (string, error) { return u.find(ctx, telegram) }

// Linear returns where Linear delivers webhooks and sends people after they
// authorized an App.
func (u *URLs) Linear(ctx context.Context) (string, error) { return u.find(ctx, linear) }

// Plane returns the same for Plane.
func (u *URLs) Plane(ctx context.Context) (string, error) { return u.find(ctx, plane) }

// MCPOAuth returns where the authorization servers of MCP servers send people.
func (u *URLs) MCPOAuth(ctx context.Context) (string, error) { return u.find(ctx, mcpOAuth) }

// GitWebhooks returns where Git hosts report pushes.
func (u *URLs) GitWebhooks(ctx context.Context) (string, error) { return u.find(ctx, gitWebhooks) }

// Dashboard returns where the dashboard is, if that is known.
func (u *URLs) Dashboard(ctx context.Context) (string, error) { return u.find(ctx, dashboard) }

func (u *URLs) find(ctx context.Context, use agentsv1.PublicAddressUse) (string, error) {
	address, err := u.address(ctx, use, u.Settings)
	return address.GetBaseUrl(), err
}

// Settings returns what is set for the whole deployment.
func (u *URLs) Settings(ctx context.Context) (*agentsv1.DeploymentSettings, error) {
	if u.stores.Deployment == nil {
		return &agentsv1.DeploymentSettings{}, nil
	}
	settings, err := u.stores.Deployment.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the addresses of the deployment: %w", err)
	}
	return settings, nil
}

// Addresses returns the address in use for every purpose, given the settings of
// the deployment.
func (u *URLs) Addresses(ctx context.Context, settings *agentsv1.DeploymentSettings) ([]*agentsv1.PublicAddress, error) {
	var out []*agentsv1.PublicAddress
	for _, use := range []agentsv1.PublicAddressUse{telegram, linear, plane, mcpOAuth, gitWebhooks, dashboard} {
		address, err := u.address(ctx, use, func(context.Context) (*agentsv1.DeploymentSettings, error) { return settings, nil })
		if err != nil {
			return nil, err
		}
		out = append(out, address)
	}
	return out, nil
}

// address asks the sources in their order, and settings only if it gets there.
func (u *URLs) address(ctx context.Context, use agentsv1.PublicAddressUse, settings func(context.Context) (*agentsv1.DeploymentSettings, error)) (*agentsv1.PublicAddress, error) {
	address := &agentsv1.PublicAddress{Use: use, ConfigurationBaseUrl: u.file[use]}
	for _, from := range []struct {
		source agentsv1.PublicAddressSource
		ask    func() (string, error)
	}{
		{agentsv1.PublicAddressSource_PUBLIC_ADDRESS_SOURCE_PLATFORM, func() (string, error) { return u.own(ctx, use) }},
		{agentsv1.PublicAddressSource_PUBLIC_ADDRESS_SOURCE_DEPLOYMENT, func() (string, error) {
			common, err := settings(ctx)
			return forUse(use, common), err
		}},
		{agentsv1.PublicAddressSource_PUBLIC_ADDRESS_SOURCE_CONFIGURATION, func() (string, error) { return u.file[use], nil }},
	} {
		found, err := from.ask()
		if err != nil {
			return nil, err
		}
		if found = clean(found); found != "" {
			address.BaseUrl, address.Source = found, from.source
			break
		}
	}
	return address, nil
}

// forUse returns the address of the whole deployment that is meant for use.
func forUse(use agentsv1.PublicAddressUse, settings *agentsv1.DeploymentSettings) string {
	switch {
	case use == dashboard:
		return settings.GetDashboardBaseUrl()
	case use == telegram && !strings.HasPrefix(settings.GetPublicBaseUrl(), "https://"):
		return "" // Telegram delivers only to https
	default:
		return settings.GetPublicBaseUrl()
	}
}

// own returns the address that was set for one platform alone.
func (u *URLs) own(ctx context.Context, use agentsv1.PublicAddressUse) (own string, err error) {
	switch {
	case use == telegram && u.stores.Telegram != nil:
		var settings *agentsv1.TelegramSettings
		settings, err = u.stores.Telegram.Get(ctx)
		own = settings.GetWebhookBaseUrl()
	case use == linear && u.stores.Linear != nil:
		var settings *agentsv1.LinearSettings
		settings, err = u.stores.Linear.Get(ctx)
		own = settings.GetPublicBaseUrl()
	case use == plane && u.stores.Plane != nil:
		var settings *agentsv1.PlaneSettings
		settings, err = u.stores.Plane.Get(ctx)
		own = settings.GetPublicBaseUrl()
	}
	if err != nil {
		return "", fmt.Errorf("read the address of this platform: %w", err)
	}
	return own, nil
}
