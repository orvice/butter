package publicurl

import (
	"context"
	"errors"
	"testing"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/deploymentsetting"
	deploymentmemory "go.orx.me/apps/butter/internal/repo/deploymentsetting/memory"
	linearmemory "go.orx.me/apps/butter/internal/repo/linearsetting/memory"
	planememory "go.orx.me/apps/butter/internal/repo/planesetting/memory"
	telegrammemory "go.orx.me/apps/butter/internal/repo/telegramsetting/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	platform      = agentsv1.PublicAddressSource_PUBLIC_ADDRESS_SOURCE_PLATFORM
	deployment    = agentsv1.PublicAddressSource_PUBLIC_ADDRESS_SOURCE_DEPLOYMENT
	configuration = agentsv1.PublicAddressSource_PUBLIC_ADDRESS_SOURCE_CONFIGURATION
)

type want struct {
	url    string
	source agentsv1.PublicAddressSource
}

// check compares what each lookup and Addresses say.
func check(t *testing.T, what string, u *URLs, wants map[agentsv1.PublicAddressUse]want) {
	t.Helper()
	settings, err := u.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	addresses, err := u.Addresses(t.Context(), settings)
	if err != nil || len(addresses) != 6 {
		t.Fatalf("%s: Addresses = %v, %v", what, addresses, err)
	}
	lookups := map[agentsv1.PublicAddressUse]Lookup{
		telegram: u.Telegram, linear: u.Linear, plane: u.Plane, mcpOAuth: u.MCPOAuth, gitWebhooks: u.GitWebhooks, dashboard: u.Dashboard,
	}
	for _, address := range addresses {
		w := wants[address.GetUse()]
		if address.GetBaseUrl() != w.url || address.GetSource() != w.source || address.GetConfigurationBaseUrl() != u.file[address.GetUse()] {
			t.Errorf("%s: %v, want %v", what, address, w)
		}
		if got, err := lookups[address.GetUse()](t.Context()); err != nil || got != w.url {
			t.Errorf("%s: %v is %q, %v, want %q", what, address.GetUse(), got, err, w.url)
		}
	}
}

func TestTheOrderOfTheSources(t *testing.T) {
	ctx := t.Context()
	stores := Stores{Deployment: deploymentmemory.New(), Telegram: telegrammemory.New(), Linear: linearmemory.New(), Plane: planememory.New()}
	u := &URLs{}
	check(t, "nothing", u, nil)
	u.Configure(&config.AppConfig{
		MCPOAuth: config.MCPOAuthConfig{CallbackBaseURL: " https://file-mcp/ ", DashboardBaseURL: "https://file-dash/app/"},
		Git:      config.GitConfig{WebhookBaseURL: "https://file-git"},
	})
	u.SetStores(stores)
	file := map[agentsv1.PublicAddressUse]want{
		mcpOAuth: {"https://file-mcp", configuration}, gitWebhooks: {"https://file-git", configuration}, dashboard: {"https://file-dash/app", configuration},
	}
	// An upgrade changes nothing: the addresses of the file are for nobody else.
	check(t, "the file", u, file)

	put := func(settings *agentsv1.DeploymentSettings) {
		t.Helper()
		if _, err := stores.Deployment.Put(ctx, settings); err != nil {
			t.Fatal(err)
		}
	}
	put(&agentsv1.DeploymentSettings{PublicBaseUrl: "https://common"})
	check(t, "one address for all", u, map[agentsv1.PublicAddressUse]want{
		telegram: {"https://common", deployment}, linear: {"https://common", deployment}, plane: {"https://common", deployment},
		mcpOAuth: {"https://common", deployment}, gitWebhooks: {"https://common", deployment}, dashboard: file[dashboard],
	})
	put(&agentsv1.DeploymentSettings{PublicBaseUrl: "http://localhost:8080", DashboardBaseUrl: "http://localhost:5173"})
	check(t, "on this machine, where Telegram does not deliver", u, map[agentsv1.PublicAddressUse]want{
		linear: {"http://localhost:8080", deployment}, plane: {"http://localhost:8080", deployment}, mcpOAuth: {"http://localhost:8080", deployment},
		gitWebhooks: {"http://localhost:8080", deployment}, dashboard: {"http://localhost:5173", deployment},
	})

	_, err := stores.Telegram.Put(ctx, &agentsv1.TelegramSettings{WebhookBaseUrl: "https://own-telegram"})
	_, err2 := stores.Linear.Put(ctx, &agentsv1.LinearSettings{PublicBaseUrl: "https://own-linear"})
	_, err3 := stores.Plane.Put(ctx, &agentsv1.PlaneSettings{PublicBaseUrl: "https://own-plane"})
	if err := errors.Join(err, err2, err3); err != nil {
		t.Fatal(err)
	}
	put(&agentsv1.DeploymentSettings{PublicBaseUrl: "https://common", DashboardBaseUrl: "https://dash"})
	check(t, "addresses of their own", u, map[agentsv1.PublicAddressUse]want{
		telegram: {"https://own-telegram", platform}, linear: {"https://own-linear", platform}, plane: {"https://own-plane", platform},
		mcpOAuth: {"https://common", deployment}, gitWebhooks: {"https://common", deployment}, dashboard: {"https://dash", deployment},
	})
	put(&agentsv1.DeploymentSettings{})
	check(t, "only those of their own, as before this setting", u, map[agentsv1.PublicAddressUse]want{
		telegram: {"https://own-telegram", platform}, linear: {"https://own-linear", platform}, plane: {"https://own-plane", platform},
		mcpOAuth: file[mcpOAuth], gitWebhooks: file[gitWebhooks], dashboard: file[dashboard],
	})
}

// A database that does not answer is no reason to send a callback to the address
// of the file, which an admin may have replaced.
func TestWithoutADatabase(t *testing.T) {
	u := New(Stores{Deployment: down{}})
	u.Configure(&config.AppConfig{MCPOAuth: config.MCPOAuthConfig{CallbackBaseURL: "https://file"}})
	if got, err := u.MCPOAuth(t.Context()); got != "" || !errors.Is(err, errDown) {
		t.Errorf("MCPOAuth = %q, %v, want the error", got, err)
	}
	if got, err := u.Settings(t.Context()); got != nil || err == nil {
		t.Errorf("Settings = %v, %v, want the error", got, err)
	}
}

var errDown = errors.New("the database is down")

type down struct{ deploymentsetting.Repository }

func (down) Get(context.Context) (*agentsv1.DeploymentSettings, error) { return nil, errDown }
