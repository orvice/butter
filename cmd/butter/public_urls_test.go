package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/postgres"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	telegrampostgres "go.orx.me/apps/butter/internal/repo/telegram/postgres"
	"go.orx.me/apps/butter/internal/testsupport/s3fake"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// An admin sets the addresses of the deployment at one process. Everything that
// hands one out does so at another, which has been running since before.
func TestPublicAddresses(t *testing.T) {
	cfg := configure(t, s3fake.New(t).URL(), object{
		"outbound": object{"allow": []string{"127.0.0.1"}},
		"git":      object{"encryption_key": "0123456789abcdef0123456789abcdef", "webhook_base_url": "https://git.file.example/", "reconcile_interval": "24h"},
		"mcp_oauth": object{
			"encryption_key": "0123456789abcdef0123456789abcdef", "callback_base_url": "https://mcp.file.example", "allow_insecure_http": true,
			"dashboard_base_url": "https://dash.file.example",
		},
	})
	admin, other := launch(t, cfg), launch(t, cfg)
	admin.ready(t)
	other.ready(t)
	admin.login(t)
	alice := newParty(t, admin, "alice")
	alice.url = other.url

	issuer := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(issuer.Close)
	alice.must(t, "ModelProviderService/CreateModelProvider", `{"model_provider":{"name":"model","type":"openai","base_url":"`+nowhere+`","api_key":"k","models":[{"name":"model-a"}]}}`)
	alice.must(t, "AgentService/CreateAgent", `{"agent":{"name":"a","agent_id":"a","type":"AGENT_TYPE_LLM","config":{"model":"model-a"}}}`)
	alice.must(t, "MCPServerService/CreateMCPServer", `{"mcp_server":{"id":"mcp","name":"mcp","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"`+nowhere+`/mcp",
		"auth":{"type":"MCP_SERVER_AUTH_TYPE_OAUTH2","oauth2":{"client_id":"c","authorization_url":"`+issuer.URL+`/authorize","token_url":"`+issuer.URL+`/token"}}}}`)
	linear := at(t, alice.must(t, "LinearAppService/CreateLinearApp", `{"app":{"display_name":"x","client_id":"linear-client","agent_id":"a"},"client_secret":"s"}`), "app", "id")
	plane := at(t, alice.must(t, "PlaneAppService/CreatePlaneApp", `{"app":{"display_name":"x","client_id":"plane-client","agent_id":"a"},"client_secret":"s"}`), "app", "id")
	// Telegram would be asked about the token of a channel made with the API.
	_, err := telegrampostgres.New(postgres.NewClient(openPostgres(t, cfg))).CreateChannel(t.Context(), alice.workspace, &agentsv1.TelegramChannel{
		Id: "telegram", Key: "bot", BotId: "1", ReceiveMode: agentsv1.TelegramReceiveMode_TELEGRAM_RECEIVE_MODE_WEBHOOK,
	}, telegramrepo.ChannelCredentials{})
	check(t, err)
	host := at(t, admin.must(t, "GitHostService/CreateGitHost", `{"host":{"name":"Git","kind":"GIT_HOST_KIND_GITHUB","api_base_url":"`+nowhere+`"}}`), "host", "id")
	alice.must(t, "WorkspaceRepoBindingService/PutWorkspaceRepoBinding", `{"binding":{"git_host_id":"`+host+`","repository":"team/repository","branch":"main","write_mode":"REPO_BINDING_WRITE_MODE_DIRECT_COMMIT"}}`)
	alice.must(t, "WorkspaceRepoBindingService/SetWorkspaceRepoBindingCredential", `{"pat":"p"}`)

	// redirect returns where an authorization server is told to send the browser.
	redirect := func(answer map[string]any, key string) string {
		authorize, err := url.Parse(at(t, answer, key))
		check(t, err)
		return authorize.Query().Get("redirect_uri")
	}
	// Where a browser goes after a callback that leads nowhere.
	stop := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	landing := func(path string) string {
		resp, err := stop.Get(strings.TrimSuffix(other.url, "/api") + path)
		check(t, err)
		check(t, resp.Body.Close())
		return resp.Header.Get("Location")
	}
	for _, tc := range []struct {
		what, rpc, body                                        string // what the admin does first
		telegram, linear, plane, mcpOAuth, gitWebhooks, dashes string
	}{
		{"only the file", "", "", "", "", "", "https://mcp.file.example", "https://git.file.example", "https://dash.file.example"},
		{"one address", "DeploymentAdminService/UpdateDeploymentSettings", `{"settings":{"public_base_url":"https://b.example/"}}`,
			"https://b.example", "https://b.example", "https://b.example", "https://b.example", "https://b.example", "https://dash.file.example"},
		{"and the dashboard", "DeploymentAdminService/UpdateDeploymentSettings", `{"settings":{"public_base_url":"https://b.example","dashboard_base_url":"https://dash.example"}}`,
			"https://b.example", "https://b.example", "https://b.example", "https://b.example", "https://b.example", "https://dash.example"},
		{"another one for Telegram", "TelegramAdminService/UpdateTelegramSettings", `{"settings":{"webhook_base_url":"https://t.example"}}`,
			"https://t.example", "https://b.example", "https://b.example", "https://b.example", "https://b.example", "https://dash.example"},
		{"all but that one cleared", "DeploymentAdminService/UpdateDeploymentSettings", `{"settings":{}}`,
			"https://t.example", "", "", "https://mcp.file.example", "https://git.file.example", "https://dash.file.example"},
	} {
		if tc.rpc != "" {
			admin.must(t, tc.rpc, tc.body)
		}
		check := func(name, got, base, path string) {
			t.Helper()
			want := ""
			if base != "" {
				want = base + path
			}
			if got != want {
				t.Errorf("%s: %s is %q, want %q", tc.what, name, got, want)
			}
		}
		text := func(answer map[string]any, object, field string) string {
			text, _ := answer[object].(map[string]any)[field].(string)
			return text
		}
		check("the webhook of Telegram", text(alice.must(t, "TelegramChannelService/GetTelegramChannelStatus", `{"channel_id":"telegram"}`), "status", "webhook_url"), tc.telegram, "/api/telegram/webhook/telegram")
		app := alice.must(t, "LinearAppService/GetLinearApp", `{"id":"`+linear+`"}`)
		check("the callback of Linear", text(app, "app", "callback_url"), tc.linear, "/api/linear/oauth/callback")
		check("the webhook of Linear", text(app, "app", "webhook_url"), tc.linear, "/api/linear/webhook/"+linear)
		app = alice.must(t, "PlaneAppService/GetPlaneApp", `{"id":"`+plane+`"}`)
		check("the callback of Plane", text(app, "app", "callback_url"), tc.plane, "/api/plane/oauth/callback")
		check("the webhook of Plane", text(app, "app", "webhook_url"), tc.plane, "/api/plane/webhook/"+plane)
		if tc.linear != "" {
			check("the redirect of Linear", redirect(alice.must(t, "LinearAppService/BeginLinearInstall", `{"app_id":"`+linear+`"}`), "authorize_url"), tc.linear, "/api/linear/oauth/callback")
			check("the redirect of Plane", redirect(alice.must(t, "PlaneAppService/BeginPlaneInstall", `{"app_id":"`+plane+`"}`), "authorize_url"), tc.plane, "/api/plane/oauth/callback")
		}
		check("the redirect of an MCP server", redirect(alice.must(t, "MCPServerService/StartMCPServerOAuth", `{"server_id":"mcp"}`), "authorization_url"), tc.mcpOAuth, "/api/mcp/oauth/callback")
		check("the webhook of the repository", at(t, alice.must(t, "WorkspaceRepoBindingService/ConfigureWebhookSecret", `{}`), "callback_url"), tc.gitWebhooks, "/api/webhooks/repository/"+alice.workspace)
		for path, want := range map[string]string{
			"/api/mcp/oauth/callback?error=x":    "/mcp-servers?mcp_oauth=error",
			"/api/linear/oauth/callback?state=x": "/linear-apps?linear_install=error&reason=state_invalid",
			"/api/plane/oauth/callback?state=x":  "/plane-apps?plane_install=error&reason=state_invalid",
		} {
			check("the page after "+path, landing(path), tc.dashes, want)
		}
	}
}
