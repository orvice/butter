package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"go.orx.me/apps/butter/internal/mcpoauth"
	"go.orx.me/apps/butter/internal/publicurl"
	"go.orx.me/apps/butter/internal/repo/config/memory"
	mcpoauthrepo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	mcpoauthmemory "go.orx.me/apps/butter/internal/repo/mcpoauth/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestMCPServerServiceServer_OAuthValidation(t *testing.T) {
	store := memory.New()
	svc := NewMCPServerServiceServer(store)
	_, err := svc.CreateMCPServer(testCtx(), connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: &agentsv1.MCPServer{
		Id:        "oauth-unspecified",
		Name:      "OAuth Unspecified",
		Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_UNSPECIFIED,
		Auth:      oauthAuth("https://issuer.example.com/authorize", "https://issuer.example.com/token"),
	}}))
	if twerr, ok := err.(*connect.Error); !ok || twerr.Code() != connect.CodeInvalidArgument {
		t.Fatalf("expected invalid argument for unsupported transport, got %v", err)
	}

	_, err = svc.CreateMCPServer(testCtx(), connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: &agentsv1.MCPServer{
		Id:        "oauth-http",
		Name:      "OAuth HTTP",
		Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
		Url:       "https://mcp.example.com/mcp",
		Auth:      oauthAuth("https://issuer.example.com/authorize", "https://issuer.example.com/token"),
	}}))
	if err != nil {
		t.Fatalf("expected remote oauth server to validate: %v", err)
	}
}

// oauthService is one that can complete a flow.
func oauthService(connections mcpoauthrepo.Repository) *mcpoauth.Service {
	svc := mcpoauth.NewService(connections, mcpoauth.NewMemoryFlowStore(), func() mcpoauth.Config {
		return mcpoauth.Config{EncryptionKey: "0123456789abcdef0123456789abcdef"}
	})
	svc.SetBaseURLs(publicurl.Fixed("http://127.0.0.1:8080"), publicurl.Fixed(""))
	return svc
}

func TestMCPServerServiceServer_OAuthStatusAndDisconnect(t *testing.T) {
	store := memory.New()
	svc := NewMCPServerServiceServer(store)
	oauthRepo := mcpoauthmemory.New()
	svc.SetOAuthService(oauthService(oauthRepo))
	_, err := svc.CreateMCPServer(testCtx(), connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: &agentsv1.MCPServer{
		Id:        "oauth-http",
		Name:      "OAuth HTTP",
		Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
		Url:       "https://mcp.example.com/mcp",
		Auth:      oauthAuth("https://issuer.example.com/authorize", "https://issuer.example.com/token"),
	}}))
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	status, err := svc.GetMCPServerOAuthStatus(testCtx(), connect.NewRequest(&agentsv1.GetMCPServerOAuthStatusRequest{ServerId: "oauth-http"}))
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.Msg.GetStatus().GetState() != agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_DISCONNECTED {
		t.Fatalf("expected disconnected, got %v", status.Msg.GetStatus().GetState())
	}
	if _, err := svc.DisconnectMCPServerOAuth(testCtx(), connect.NewRequest(&agentsv1.DisconnectMCPServerOAuthRequest{ServerId: "oauth-http"})); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if _, err := svc.GetMCPServer(testCtx(), connect.NewRequest(&agentsv1.GetMCPServerRequest{Id: "oauth-http"})); err != nil {
		t.Fatalf("disconnect deleted MCP config: %v", err)
	}
}

func TestMCPServerServiceServer_ListToolsOAuthMissingConnection(t *testing.T) {
	store := memory.New()
	svc := NewMCPServerServiceServer(store)
	oauthRepo := mcpoauthmemory.New()
	resolver := mcpoauth.NewResolver(oauthRepo, func() mcpoauth.Config {
		return mcpoauth.Config{EncryptionKey: "0123456789abcdef0123456789abcdef"}
	})
	svc.SetMCPHTTPClientFactory(resolver)
	_, err := svc.CreateMCPServer(testCtx(), connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: &agentsv1.MCPServer{
		Id:        "oauth-http",
		Name:      "OAuth HTTP",
		Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
		Url:       "http://127.0.0.1:1/mcp",
		Auth:      oauthAuth("https://issuer.example.com/authorize", "https://issuer.example.com/token"),
	}}))
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	resp, err := svc.ListMCPTools(testCtx(), connect.NewRequest(&agentsv1.ListMCPToolsRequest{ServerId: "oauth-http"}))
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if got := resp.Msg.GetErrors()["oauth-http"]; !strings.Contains(got, "authorization") {
		t.Fatalf("expected authorization error, got %q", got)
	}
}

func oauthAuth(authURL, tokenURL string) *agentsv1.MCPServerAuth {
	return &agentsv1.MCPServerAuth{
		Type: agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2,
		Oauth2: &agentsv1.MCPServerOAuth2Config{
			ClientId:         "client",
			AuthorizationUrl: authURL,
			TokenUrl:         tokenURL,
		},
	}
}

// stuckConnections does not delete while it is stuck.
type stuckConnections struct {
	mcpoauthrepo.Repository
	stuck bool
}

func (r *stuckConnections) Delete(ctx context.Context, workspaceID, serverID string) error {
	if r.stuck {
		return errors.New("the database is away")
	}
	return r.Repository.Delete(ctx, workspaceID, serverID)
}

type refusingRuntime struct{}

func (refusingRuntime) ReloadRunner(context.Context) error   { return errors.New("an agent needs it") }
func (refusingRuntime) ReloadChannels(context.Context) error { return nil }

func TestADeletedServerLeavesNoConnection(t *testing.T) {
	svc := NewMCPServerServiceServer(memory.New())
	connections := &stuckConnections{Repository: mcpoauthmemory.New()}
	svc.SetOAuthService(mcpoauth.NewService(connections, mcpoauth.NewMemoryFlowStore(), nil))
	server := testMCPServer("srv", "srv")
	server.Auth = oauthAuth("https://issuer.example.com/authorize", "https://issuer.example.com/token")
	if _, err := svc.CreateMCPServer(testCtx(), connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: server})); err != nil {
		t.Fatal(err)
	}
	if err := connections.Save(t.Context(), &mcpoauthrepo.Connection{WorkspaceID: wsTest, ServerID: "srv"}); err != nil {
		t.Fatal(err)
	}
	remove := func() error {
		_, err := svc.DeleteMCPServer(testCtx(), connect.NewRequest(&agentsv1.DeleteMCPServerRequest{Id: "srv"}))
		return err
	}
	connections.stuck = true
	if err := remove(); err == nil {
		t.Error("the server is deleted, but its connection is not")
	}
	storedServer(t, svc, "srv") // so that the user can try again
	connections.stuck = false
	// An agent that uses the server keeps the runtime from loading without it.
	svc.SetRuntime(refusingRuntime{})
	if err := remove(); err == nil {
		t.Error("a server in use was deleted")
	}
	storedServer(t, svc, "srv")
	if _, err := connections.Get(t.Context(), wsTest, "srv"); err != nil {
		t.Errorf("a refused deletion took the connection: %v", err)
	}
	svc.SetRuntime(nil)
	if err := remove(); err != nil {
		t.Errorf("the last attempt: %v", err)
	}
	gone := func(when string) {
		t.Helper()
		if _, err := connections.Get(t.Context(), wsTest, "srv"); !errors.Is(err, mcpoauthrepo.ErrNotFound) {
			t.Errorf("%s, the connection is there: %v", when, err)
		}
	}
	gone("after the deletion")

	// An authorization that was under way is finished now. It is not for the next
	// server of that ID.
	if err := connections.Save(t.Context(), &mcpoauthrepo.Connection{WorkspaceID: wsTest, ServerID: "srv"}); err != nil {
		t.Fatal(err)
	}
	create := func() error {
		_, err := svc.CreateMCPServer(testCtx(), connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: server}))
		return err
	}
	connections.stuck = true
	if err := create(); err == nil {
		t.Error("a server was created with somebody's connection")
	}
	connections.stuck = false
	if err := create(); err != nil {
		t.Errorf("the second attempt to create it: %v", err)
	}
	gone("with the new server")
	// Creating it once more fails, and leaves the connection alone.
	if err := connections.Save(t.Context(), &mcpoauthrepo.Connection{WorkspaceID: wsTest, ServerID: "srv"}); err != nil {
		t.Fatal(err)
	}
	if err := create(); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Errorf("creating it twice: %v", err)
	}
	if _, err := connections.Get(t.Context(), wsTest, "srv"); err != nil {
		t.Errorf("a refused creation took the connection: %v", err)
	}
}

func TestTheStatusAsksForAuthorizationAfterAMove(t *testing.T) {
	svc := NewMCPServerServiceServer(memory.New())
	connections := mcpoauthmemory.New()
	svc.SetOAuthService(mcpoauth.NewService(connections, mcpoauth.NewMemoryFlowStore(), nil))
	server := testMCPServer("srv", "srv")
	server.Auth = oauthAuth("https://issuer.example.com/authorize", "https://issuer.example.com/token")
	if _, err := svc.CreateMCPServer(testCtx(), connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: server})); err != nil {
		t.Fatal(err)
	}
	const connected, reauthorize = agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_CONNECTED, agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED
	if err := connections.Save(t.Context(), &mcpoauthrepo.Connection{WorkspaceID: wsTest, ServerID: "srv", ServerAddress: "https://mcp.example.com", State: connected}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		url  string
		want agentsv1.MCPOAuthConnectionState
	}{{"https://mcp.example.com/v2", connected}, {"https://mcp.example.org/mcp", reauthorize}, {"https://mcp.example.com/mcp", connected}} {
		server.Url = tc.url
		if _, err := svc.UpdateMCPServer(testCtx(), connect.NewRequest(&agentsv1.UpdateMCPServerRequest{McpServer: server})); err != nil {
			t.Fatal(err)
		}
		got, err := svc.GetMCPServerOAuthStatus(testCtx(), connect.NewRequest(&agentsv1.GetMCPServerOAuthStatusRequest{ServerId: "srv"}))
		if err != nil || got.Msg.GetStatus().GetState() != tc.want {
			t.Errorf("status at %s = %v, %v, want %v", tc.url, got, err, tc.want)
		}
	}
}

// Between the start of an authorization and its end, the server can move or go.
func TestTheEndOfAnAuthorization(t *testing.T) {
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"access","expires_in":3600}`))
	}))
	defer token.Close()
	const connected, reauthorize = agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_CONNECTED, agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED
	for name, tc := range map[string]struct {
		meanwhile func(*MCPServerServiceServer, *agentsv1.MCPServer) error
		want      agentsv1.MCPOAuthConnectionState // none if the server is gone
	}{
		"nothing happens": {func(*MCPServerServiceServer, *agentsv1.MCPServer) error { return nil }, connected},
		"it moves": {func(svc *MCPServerServiceServer, srv *agentsv1.MCPServer) error {
			srv.Url = "https://elsewhere.example/mcp"
			_, err := svc.UpdateMCPServer(testCtx(), connect.NewRequest(&agentsv1.UpdateMCPServerRequest{McpServer: srv}))
			return err
		}, reauthorize},
		"it is deleted": {func(svc *MCPServerServiceServer, srv *agentsv1.MCPServer) error {
			_, err := svc.DeleteMCPServer(testCtx(), connect.NewRequest(&agentsv1.DeleteMCPServerRequest{Id: srv.GetId()}))
			return err
		}, 0},
	} {
		for _, callback := range []bool{false, true} {
			t.Run(fmt.Sprint(name, ", callback: ", callback), func(t *testing.T) {
				svc, connections := NewMCPServerServiceServer(memory.New()), mcpoauthmemory.New()
				svc.SetOAuthService(oauthService(connections))
				srv := testMCPServer("srv", "srv")
				srv.Auth = oauthAuth("https://issuer.example.com/authorize", token.URL)
				if _, err := svc.CreateMCPServer(testCtx(), connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: srv})); err != nil {
					t.Fatal(err)
				}
				flow, err := svc.StartMCPServerOAuth(testCtx(), connect.NewRequest(&agentsv1.StartMCPServerOAuthRequest{ServerId: "srv"}))
				if err != nil {
					t.Fatal(err)
				}
				login, _ := url.Parse(flow.Msg.GetAuthorizationUrl())
				if err := tc.meanwhile(svc, srv); err != nil {
					t.Fatal(err)
				}
				var got *agentsv1.MCPOAuthConnectionStatus
				if callback {
					_, got, err = svc.CompleteMCPServerOAuthCallback(t.Context(), login.Query().Get("state"), "code")
				} else {
					var resp *connect.Response[agentsv1.CompleteMCPServerOAuthResponse]
					resp, err = svc.CompleteMCPServerOAuth(testCtx(), connect.NewRequest(&agentsv1.CompleteMCPServerOAuthRequest{FlowId: flow.Msg.GetFlowId(), Code: "code", State: login.Query().Get("state")}))
					if err == nil {
						got = resp.Msg.GetStatus()
					}
				}
				if got.GetState() != tc.want {
					t.Errorf("the state is %v, %v, want %v", got.GetState(), err, tc.want)
				}
				// The page the browser comes back to only knows success and failure.
				if fails := tc.want == 0 || callback && tc.want != connected; fails != (err != nil) {
					t.Errorf("err = %v, want one: %v", err, fails)
				}
				if _, err := connections.Get(t.Context(), wsTest, "srv"); errors.Is(err, mcpoauthrepo.ErrNotFound) != (tc.want == 0) {
					t.Errorf("the connection: %v", err)
				}
			})
		}
	}
}
