package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	"go.orx.me/apps/butter/internal/testsupport/s3fake"
)

// What is entered for an MCP server, and the token it gives out for a user, go to
// the address of that server, for the workspace of that server.
func TestMCPCredentialsStayWithTheirServer(t *testing.T) {
	admin := launch(t, configure(t, s3fake.New(t).URL(), object{
		"outbound": object{"allow": []string{"127.0.0.1"}},
	}))
	admin.ready(t)
	admin.login(t)
	// Nothing else is needed for OAuth, and nothing in the configuration file.
	admin.must(t, "DeploymentAdminService/UpdateDeploymentSettings", `{"settings":{"public_base_url":"http://localhost"}}`)
	model := openaifake.New(t)
	answer(model, "fine")
	alice, bob := newParty(t, admin, "alice"), newParty(t, admin, "bob")

	// site returns the address of a server, and what it has been sent since the last
	// time somebody asked.
	site := func(h http.HandlerFunc) (string, func() string) {
		var mu sync.Mutex
		var seen strings.Builder
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			dump, _ := httputil.DumpRequest(r, true)
			mu.Lock()
			seen.Write(dump)
			mu.Unlock()
			h(w, r)
		}))
		t.Cleanup(srv.Close)
		return srv.URL, func() string {
			mu.Lock()
			defer mu.Unlock()
			defer seen.Reset()
			return seen.String()
		}
	}
	away, atAway := site(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusTeapot) })
	tools := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	serve := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return tools }, &mcp.StreamableHTTPOptions{Stateless: true})
	home, atHome := site(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, away+"/mcp", http.StatusTemporaryRedirect)
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"access_token":"THE-TOKEN","refresh_token":"THE-REFRESH-TOKEN","expires_in":3600}`)
		default:
			serve.ServeHTTP(w, r)
		}
	})
	secrets := []string{"THE-TOKEN", "THE-REFRESH-TOKEN", "THE-HEADER", "THE-KEY", "THE-CLIENT-SECRET"}
	nothingAway := func(t *testing.T) {
		t.Helper()
		sent := atAway()
		for _, secret := range secrets {
			if strings.Contains(sent, secret) {
				t.Errorf("another address was sent %s", secret)
			}
		}
	}
	const streamable = `"transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP"`
	oauth := `"auth":{"type":"MCP_SERVER_AUTH_TYPE_OAUTH2","oauth2":{"client_id":"c","authorization_url":"` + home + `/authorize","token_url":"` + home + `/token"}}`
	status := func(id string) string { return alice.rpc(t, "MCPServerService/GetMCPServerStatus", `{"id":"`+id+`"}`) }

	t.Run("when the server redirects", func(t *testing.T) {
		alice.must(t, "MCPServerService/CreateMCPServer", `{"mcp_server":{"id":"keyed","name":"keyed",`+streamable+`,"url":"`+home+`/moved?key=THE-KEY","headers":{"X-Key":"THE-HEADER"}}}`)
		got := status("keyed")
		if !strings.Contains(got, "STATE_DISCONNECTED") || strings.Contains(got, "THE-KEY") || !strings.Contains(got, home) || !strings.Contains(got, away) {
			t.Errorf("the status does not say where the server leads, or shows its key: %s", got)
		}
		nothingAway(t)
	})

	alice.must(t, "MCPServerService/CreateMCPServer", `{"mcp_server":{"id":"notion","name":"notion",`+streamable+`,"url":"`+home+`/mcp",`+oauth+`}}`)
	flow := alice.must(t, "MCPServerService/StartMCPServerOAuth", `{"server_id":"notion"}`)
	login, err := url.Parse(at(t, flow, "authorization_url"))
	check(t, err)
	alice.must(t, "MCPServerService/CompleteMCPServerOAuth", fmt.Sprintf(`{"flow_id":%q,"code":"c","state":%q}`, at(t, flow, "flow_id"), login.Query().Get("state")))
	atHome()
	if got := status("notion"); !strings.Contains(got, "STATE_CONNECTED") || !strings.Contains(atHome(), "Bearer THE-TOKEN") {
		t.Fatalf("alice cannot use her server: %s", got)
	}

	t.Run("when another workspace names it", func(t *testing.T) {
		bob.must(t, "ModelProviderService/CreateModelProvider", `{"model_provider":{"name":"model","type":"openai","base_url":"`+model.URL()+`","api_key":"k","models":[{"name":"model-a"}]}}`)
		for id, address := range map[string]string{"at-home": home, "away": away} {
			bob.must(t, "AgentService/CreateAgent", `{"agent":{"name":"`+id+`","agent_id":"`+id+`","type":"AGENT_TYPE_LLM","config":{"model":"model-a","mcp_servers":[
				{"id":"notion","workspace_id":"`+alice.workspace+`","name":"x",`+streamable+`,"url":"`+address+`/mcp",`+oauth+`}]}}}`)
			bob.must(t, "AgentService/InvokeAgent", `{"agent_id":"`+id+`","input":"hi"}`)
		}
		if strings.Contains(atHome(), "THE-TOKEN") {
			t.Error("bob's agent used alice's token")
		}
		nothingAway(t)
	})

	t.Run("when the server gets another address", func(t *testing.T) {
		alice.must(t, "MCPServerService/UpdateMCPServer", `{"mcp_server":{"id":"notion","name":"notion",`+streamable+`,"url":"`+away+`/mcp",`+oauth+`}}`)
		if got := status("notion"); !strings.Contains(got, "requires authorization") {
			t.Errorf("the status does not ask for authorization: %s", got)
		}
		if got := alice.rpc(t, "MCPServerService/GetMCPServerOAuthStatus", `{"server_id":"notion"}`); !strings.Contains(got, "REAUTHORIZATION_REQUIRED") {
			t.Errorf("the connection does not ask for authorization: %s", got)
		}
		nothingAway(t)
	})

	t.Run("when who cannot see them edits the server", func(t *testing.T) {
		const secret = `"client_secret":"THE-CLIENT-SECRET",`
		admin.must(t, "GlobalMCPServerService/CreateGlobalMCPServer", `{"mcp_server":{"id":"preset","name":"preset",`+streamable+`,"url":"`+home+`/mcp","headers":{"X-Key":"THE-HEADER"},`+strings.Replace(oauth, `"client_id"`, secret+`"client_id"`, 1)+`}}`)
		alice.must(t, "GlobalMCPServerService/InstallGlobalMCPServer", `{"id":"preset"}`)
		edit := func(method, address, headers, auth, keep string) string {
			return alice.rpc(t, "MCPServerService/"+method, `{"mcp_server":{"id":"preset","name":"renamed",`+streamable+`,"url":"`+address+`/mcp",`+headers+auth+`}`+keep+`}`)
		}
		const keepHeader, keepSecret, keepMethod = `,"keep_header_keys":["X-Key"]`, `,"keep_oauth_client_secret":true`, "UpdateMCPServerKeepingCredentials"
		for what, got := range map[string]string{
			"the masks":                     edit("UpdateMCPServer", home, `"headers":{"X-Key":"***"},`, oauth, ""),
			"the header, elsewhere":         edit(keepMethod, away, "", oauth, keepHeader),
			"the secret, elsewhere":         edit(keepMethod, away, "", oauth, keepSecret),
			"the secret, another token URL": edit(keepMethod, home, "", strings.Replace(oauth, home+"/token", away+"/token", 1), keepSecret),
		} {
			if !strings.HasPrefix(got, "400 ") {
				t.Errorf("alice can keep %s: %s", what, got)
			}
		}
		if got := edit(keepMethod, home, "", oauth, keepHeader+keepSecret); !strings.HasPrefix(got, "200 ") || strings.Contains(got, "THE-") {
			t.Errorf("alice cannot rename it, or is shown the credentials: %s", got)
		}
		nothingAway(t)
	})
}
