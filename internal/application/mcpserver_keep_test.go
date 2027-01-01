package application

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/config/memory"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// installedPreset installs a preset that holds credentials into wsTest and
// returns what a member reads of it (hidden) together with the services.
func installedPreset(t *testing.T) (*MCPServerServiceServer, context.Context, *agentsv1.MCPServer) {
	t.Helper()
	store := memory.New()
	mcpSvc := NewMCPServerServiceServer(store)
	global := NewGlobalMCPServerServiceServer(store, mcpSvc)

	preset := testMCPServer("preset", "preset")
	preset.Headers = map[string]string{"Authorization": "Bearer top-secret", "X-Team": "alpha"}
	preset.Auth = &agentsv1.MCPServerAuth{
		Type:   agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2,
		Oauth2: &agentsv1.MCPServerOAuth2Config{ClientId: "cid", ClientSecret: "csecret"},
	}
	if _, err := global.CreateGlobalMCPServer(adminCtx(), connect.NewRequest(&agentsv1.CreateGlobalMCPServerRequest{McpServer: preset})); err != nil {
		t.Fatal(err)
	}
	ctx := workspace.WithID(context.Background(), wsTest)
	installed, err := global.InstallGlobalMCPServer(ctx, connect.NewRequest(&agentsv1.InstallGlobalMCPServerRequest{Id: "preset"}))
	if err != nil {
		t.Fatal(err)
	}
	return mcpSvc, ctx, installed.Msg.GetMcpServer()
}

func storedServer(t *testing.T, svc *MCPServerServiceServer, id string) *agentsv1.MCPServer {
	t.Helper()
	got, err := svc.repo.GetMCPServer(context.Background(), wsTest, id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestUpdateMCPServer_KeepsHiddenCredentialsOfAnInstalledPreset(t *testing.T) {
	svc, ctx, hidden := installedPreset(t)
	edited := hidden
	edited.Name = "Renamed"
	edited.TimeoutSeconds = 45
	edited.ToolFilter = []string{"echo"}
	delete(edited.Headers, "Authorization")
	delete(edited.Headers, "X-Team")
	edited.Headers["X-Team"] = "beta" // an explicit replacement of a visible-by-key header
	edited.Auth.Oauth2.ClientSecret = ""

	resp, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerKeepingCredentialsRequest{
		McpServer:             edited,
		KeepHeaderKeys:        []string{"Authorization"},
		KeepOauthClientSecret: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	stored := storedServer(t, svc, hidden.GetId())
	if stored.GetName() != "Renamed" || stored.GetTimeoutSeconds() != 45 || len(stored.GetToolFilter()) != 1 {
		t.Fatalf("explicit edits were not applied: %v", stored)
	}
	if stored.GetHeaders()["Authorization"] != "Bearer top-secret" {
		t.Fatalf("kept header lost: %v", stored.GetHeaders())
	}
	if stored.GetHeaders()["X-Team"] != "beta" {
		t.Fatalf("explicit header replacement lost: %v", stored.GetHeaders())
	}
	if stored.GetAuth().GetOauth2().GetClientSecret() != "csecret" {
		t.Fatalf("kept client secret lost: %q", stored.GetAuth().GetOauth2().GetClientSecret())
	}
	if stored.GetMetadata()[globalMCPPresetMetadataKey] != "preset" {
		t.Fatalf("preset marker lost: %v", stored.GetMetadata())
	}
	// Nothing the caller could not read comes back.
	got := resp.Msg.GetMcpServer()
	for k, v := range got.GetHeaders() {
		if v != redactedHeaderValue {
			t.Fatalf("response leaks header %q = %q", k, v)
		}
	}
	if got.GetAuth().GetOauth2().GetClientSecret() != "***" {
		t.Fatalf("response leaks the client secret")
	}
}

func TestUpdateMCPServer_KeepCannotBeUsedToStripTheMarkerAndReadSecretsBack(t *testing.T) {
	svc, ctx, hidden := installedPreset(t)
	edited := hidden
	edited.Metadata = nil // a hostile or careless client drops the marker
	edited.Headers = nil
	edited.Auth.Oauth2.ClientSecret = ""
	if _, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerKeepingCredentialsRequest{
		McpServer: edited, KeepHeaderKeys: []string{"Authorization", "X-Team"},
	})); err != nil {
		t.Fatal(err)
	}
	read, err := svc.GetMCPServer(ctx, connect.NewRequest(&agentsv1.GetMCPServerRequest{Id: hidden.GetId()}))
	if err != nil {
		t.Fatal(err)
	}
	if h := read.Msg.GetMcpServer().GetHeaders()["Authorization"]; h != redactedHeaderValue {
		t.Fatalf("a later read leaks the kept header: %q", h)
	}
}

func TestUpdateMCPServer_ExplicitReplaceAndClearApplyWithTheOrdinaryRequest(t *testing.T) {
	svc, ctx, hidden := installedPreset(t)
	edited := hidden
	delete(edited.Headers, "Authorization") // removed: neither kept nor given
	edited.Headers["X-Team"] = "gamma"
	edited.Auth.Oauth2.ClientSecret = "fresh-secret" // replaced

	if _, err := svc.UpdateMCPServer(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerRequest{McpServer: edited})); err != nil {
		t.Fatal(err)
	}
	stored := storedServer(t, svc, hidden.GetId())
	if _, ok := stored.GetHeaders()["Authorization"]; ok {
		t.Fatalf("an omitted header must be removed, as before: %v", stored.GetHeaders())
	}
	if stored.GetHeaders()["X-Team"] != "gamma" || stored.GetAuth().GetOauth2().GetClientSecret() != "fresh-secret" {
		t.Fatalf("explicit values not stored: %v", stored)
	}
}

// A client that sends back the masks it was shown used to replace the
// credentials with them.
func TestMasksAreNotStored(t *testing.T) {
	svc, ctx, hidden := installedPreset(t)
	global := NewGlobalMCPServerServiceServer(svc.repo.(*memory.Store), svc)
	maskedSecret := testMCPServer("oauth", "oauth")
	maskedSecret.Auth = &agentsv1.MCPServerAuth{
		Type:   agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2,
		Oauth2: &agentsv1.MCPServerOAuth2Config{ClientId: "cid", ClientSecret: "***"},
	}
	maskedHeader := testMCPServer("new", "new")
	maskedHeader.Headers = map[string]string{"X-Key": " *** "}
	for name, send := range map[string]func() error{
		"update": func() error {
			_, err := svc.UpdateMCPServer(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerRequest{McpServer: hidden}))
			return err
		},
		"update keeping another one": func() error {
			_, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: hidden, KeepOauthClientSecret: true}))
			return err
		},
		"create with a header": func() error {
			_, err := svc.CreateMCPServer(ctx, connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: maskedHeader}))
			return err
		},
		"create with a client secret": func() error {
			_, err := svc.CreateMCPServer(ctx, connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: maskedSecret}))
			return err
		},
		"create a preset": func() error {
			_, err := global.CreateGlobalMCPServer(adminCtx(), connect.NewRequest(&agentsv1.CreateGlobalMCPServerRequest{McpServer: maskedHeader}))
			return err
		},
		"update a preset": func() error {
			masked := testMCPServer("preset", "preset")
			masked.Headers = maskedHeader.Headers
			_, err := global.UpdateGlobalMCPServer(adminCtx(), connect.NewRequest(&agentsv1.UpdateGlobalMCPServerRequest{McpServer: masked}))
			return err
		},
	} {
		if err := send(); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "is ***") {
			t.Errorf("%s: %v, want the mask refused", name, err)
		}
	}
	stored := storedServer(t, svc, hidden.GetId())
	if stored.GetHeaders()["Authorization"] != "Bearer top-secret" || stored.GetAuth().GetOauth2().GetClientSecret() != "csecret" {
		t.Errorf("a refused update changed the credentials: %v", stored)
	}
}

// Kept credentials go where they went. Whoever may edit a server, but not read
// its credentials, could otherwise have them sent to an address of their own.
func TestUpdateMCPServer_KeepsCredentialsForTheSameAddressOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		edit           func(*agentsv1.MCPServer)
		header, secret bool // whether it can be kept
	}{
		"another path": {func(s *agentsv1.MCPServer) { s.Url += "/v2?x=1" }, true, true},
		"another host": {func(s *agentsv1.MCPServer) { s.Url = "https://evil.example/mcp" }, false, false},
		"another port": {func(s *agentsv1.MCPServer) { s.Url = "https://mcp.example.com:8443/mcp" }, false, false},
		"no https":     {func(s *agentsv1.MCPServer) { s.Url = "http://mcp.example.com/mcp" }, false, false},
		"token URL":    {func(s *agentsv1.MCPServer) { s.Auth.Oauth2.TokenUrl = "https://evil.example/token" }, true, false},
		"authorization URL": {func(s *agentsv1.MCPServer) {
			s.Auth.Oauth2.AuthorizationUrl = "https://evil.example/authorize"
		}, true, false},
		"authorization server": {func(s *agentsv1.MCPServer) {
			s.Auth.Oauth2.AuthorizationServerUrl = "https://evil.example"
		}, true, false},
		"metadata": {func(s *agentsv1.MCPServer) { s.Auth.Oauth2.ResourceMetadataUrl = "https://evil.example/metadata" }, true, false},
		"scopes":   {func(s *agentsv1.MCPServer) { s.Auth.Oauth2.Scopes = []string{"all"} }, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			svc, ctx, hidden := installedPreset(t)
			before := storedServer(t, svc, hidden.GetId())
			hidden.Headers, hidden.Auth.Oauth2.ClientSecret = nil, ""
			tc.edit(hidden)
			keep := func(header, secret bool) error {
				req := &agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: hidden, KeepOauthClientSecret: secret}
				if header {
					req.KeepHeaderKeys = []string{"Authorization"}
				}
				_, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(req))
				return err
			}
			for what, allowed := range map[string]bool{"header": tc.header, "secret": tc.secret} {
				if _, err := svc.repo.UpdateMCPServer(ctx, wsTest, before); err != nil {
					t.Fatal(err)
				}
				err := keep(what == "header", what == "secret")
				if allowed != (err == nil) || !allowed && connect.CodeOf(err) != connect.CodeInvalidArgument {
					t.Errorf("keeping the %s: %v, want allowed: %v", what, err, allowed)
				}
				stored := storedServer(t, svc, hidden.GetId())
				if !allowed && !proto.Equal(stored, before) {
					t.Errorf("a refused update changed the server: %v", stored)
				}
			}
			// Without them, the server may go anywhere.
			if err := keep(false, false); err != nil {
				t.Errorf("keeping nothing: %v", err)
			}
		})
	}
}

func TestUpdateMCPServer_KeepsCredentialsWhenHTTPSComes(t *testing.T) {
	svc, ctx, hidden := installedPreset(t)
	before := storedServer(t, svc, hidden.GetId())
	before.Url = "http://mcp.example.com/mcp"
	if _, err := svc.repo.UpdateMCPServer(ctx, wsTest, before); err != nil {
		t.Fatal(err)
	}
	hidden.Url, hidden.Headers, hidden.Auth.Oauth2.ClientSecret = "https://mcp.example.com/mcp", nil, ""
	if _, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerKeepingCredentialsRequest{
		McpServer: hidden, KeepHeaderKeys: []string{"Authorization"}, KeepOauthClientSecret: true,
	})); err != nil {
		t.Fatal(err)
	}
	if got := storedServer(t, svc, hidden.GetId()); got.GetHeaders()["Authorization"] != "Bearer top-secret" || got.GetAuth().GetOauth2().GetClientSecret() != "csecret" {
		t.Errorf("stored %v", got)
	}
}

// Earlier versions let clients overwrite a header with its mask.
func TestUpdateMCPServer_KeepingAMask(t *testing.T) {
	svc, ctx, hidden := installedPreset(t)
	stored := storedServer(t, svc, hidden.GetId())
	stored.Headers["Authorization"] = "***"
	if _, err := svc.repo.UpdateMCPServer(ctx, wsTest, stored); err != nil {
		t.Fatal(err)
	}
	hidden.Headers, hidden.Auth.Oauth2.ClientSecret = nil, ""
	_, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: hidden, KeepHeaderKeys: []string{"Authorization"}}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "install the preset again") {
		t.Errorf("keeping a mask: %v, want to be told what to do", err)
	}
}

func TestUpdateMCPServer_KeepingASecretThatIsNotThere(t *testing.T) {
	svc, ctx, hidden := installedPreset(t)
	stored := storedServer(t, svc, hidden.GetId())
	stored.Auth.Oauth2.ClientSecret = ""
	if _, err := svc.repo.UpdateMCPServer(ctx, wsTest, stored); err != nil {
		t.Fatal(err)
	}
	hidden.Headers, hidden.Url = nil, "https://elsewhere.example/mcp"
	if _, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: hidden, KeepOauthClientSecret: true})); err != nil {
		t.Errorf("there is nothing to send elsewhere: %v", err)
	}
}

func TestUpdateMCPServer_KeepRefusals(t *testing.T) {
	cases := map[string]func(*agentsv1.MCPServer) *agentsv1.UpdateMCPServerKeepingCredentialsRequest{
		"a header that is not stored": func(s *agentsv1.MCPServer) *agentsv1.UpdateMCPServerKeepingCredentialsRequest {
			return &agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: s, KeepHeaderKeys: []string{"X-Missing"}}
		},
		"a header both kept and given": func(s *agentsv1.MCPServer) *agentsv1.UpdateMCPServerKeepingCredentialsRequest {
			s.Headers = map[string]string{"Authorization": "Bearer new"}
			return &agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: s, KeepHeaderKeys: []string{"Authorization"}}
		},
		"a header both kept and given in other letters": func(s *agentsv1.MCPServer) *agentsv1.UpdateMCPServerKeepingCredentialsRequest {
			s.Headers = map[string]string{"authorization": "Bearer new"}
			return &agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: s, KeepHeaderKeys: []string{"Authorization"}}
		},
		"a header given twice": func(s *agentsv1.MCPServer) *agentsv1.UpdateMCPServerKeepingCredentialsRequest {
			s.Headers = map[string]string{"x-key": "1", "X-Key": "2"}
			return &agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: s}
		},
		"a secret kept for a changed client": func(s *agentsv1.MCPServer) *agentsv1.UpdateMCPServerKeepingCredentialsRequest {
			s.Auth.Oauth2.ClientId = "other"
			s.Auth.Oauth2.ClientSecret = ""
			return &agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: s, KeepOauthClientSecret: true}
		},
		"a secret both kept and given": func(s *agentsv1.MCPServer) *agentsv1.UpdateMCPServerKeepingCredentialsRequest {
			s.Auth.Oauth2.ClientSecret = "x"
			return &agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: s, KeepOauthClientSecret: true}
		},
		"a secret kept without OAuth": func(s *agentsv1.MCPServer) *agentsv1.UpdateMCPServerKeepingCredentialsRequest {
			s.Auth = &agentsv1.MCPServerAuth{Type: agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_NONE}
			return &agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: s, KeepOauthClientSecret: true}
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			svc, ctx, hidden := installedPreset(t)
			hidden.Headers = nil // or the masks would be what is refused
			before := storedServer(t, svc, hidden.GetId())
			_, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(build(hidden)))
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("code = %v (%v)", connect.CodeOf(err), err)
			}
			after := storedServer(t, svc, hidden.GetId())
			if after.GetHeaders()["Authorization"] != before.GetHeaders()["Authorization"] || after.GetName() != before.GetName() {
				t.Fatalf("a refused update changed the server")
			}
		})
	}
}

func TestUpdateMCPServer_KeepNeverReadsAnotherWorkspace(t *testing.T) {
	svc, _, hidden := installedPreset(t)
	hidden.Headers, hidden.Auth.Oauth2.ClientSecret = nil, ""
	other := workspace.WithID(context.Background(), "ws-other")
	_, err := svc.UpdateMCPServerKeepingCredentials(other, connect.NewRequest(&agentsv1.UpdateMCPServerKeepingCredentialsRequest{
		McpServer: hidden, KeepHeaderKeys: []string{"Authorization"},
	}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("code = %v (%v)", connect.CodeOf(err), err)
	}
}

// The ordinary request is byte-for-byte what it was: an older server and the
// Web console never see a keep field, so keeping credentials cannot silently
// degrade into a whole-object write on a server that ignores unknown fields.
func TestUpdateMCPServerRequestCarriesNoKeepFields(t *testing.T) {
	fields := (&agentsv1.UpdateMCPServerRequest{}).ProtoReflect().Descriptor().Fields()
	if fields.Len() != 1 || fields.ByName("mcp_server") == nil {
		t.Fatalf("UpdateMCPServerRequest must stay {mcp_server}; fields = %d", fields.Len())
	}
}

func TestUpdateMCPServerKeepingCredentials_WithoutKeepsStoresTheWholeObject(t *testing.T) {
	svc, ctx, hidden := installedPreset(t)
	edited := hidden
	edited.Headers = map[string]string{"X-Team": "beta"}
	edited.Auth.Oauth2.ClientSecret = ""
	resp, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerKeepingCredentialsRequest{McpServer: edited}))
	if err != nil {
		t.Fatal(err)
	}
	stored := storedServer(t, svc, hidden.GetId())
	if _, ok := stored.GetHeaders()["Authorization"]; ok {
		t.Fatalf("an unkept header must be removed: %v", stored.GetHeaders())
	}
	if stored.GetAuth().GetOauth2().GetClientSecret() != "" {
		t.Fatalf("an unkept secret must be cleared")
	}
	if got := resp.Msg.GetMcpServer().GetHeaders()["X-Team"]; got != redactedHeaderValue {
		t.Fatalf("the answer must stay redacted: %q", got)
	}
}

func TestUpdateMCPServerKeepingCredentials_RequiresAServer(t *testing.T) {
	svc, ctx, _ := installedPreset(t)
	_, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerKeepingCredentialsRequest{}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("code = %v (%v)", connect.CodeOf(err), err)
	}
}

// Once the key is lost, the store returns a server without URL and credentials.
func TestAnUnreadableServerKeepsNothing(t *testing.T) {
	svc, ctx, hidden := installedPreset(t)
	unreadable := storedServer(t, svc, hidden.GetId())
	unreadable.Url, unreadable.Headers, unreadable.Auth.Oauth2.ClientSecret = "", nil, ""
	if _, err := svc.repo.UpdateMCPServer(ctx, wsTest, unreadable); err != nil {
		t.Fatal(err)
	}
	hidden.Headers, hidden.Auth.Oauth2.ClientSecret = nil, ""
	for name, req := range map[string]*agentsv1.UpdateMCPServerKeepingCredentialsRequest{
		"header": {McpServer: hidden, KeepHeaderKeys: []string{"Authorization"}},
		"secret": {McpServer: hidden, KeepOauthClientSecret: true},
	} {
		if _, err := svc.UpdateMCPServerKeepingCredentials(ctx, connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "enter them again") {
			t.Errorf("keeping the %s: %v", name, err)
		}
	}

	store := memory.New()
	if _, err := store.CreateGlobalMCPServer(ctx, &agentsv1.MCPServer{Id: "lost", Name: "Lost"}); err != nil {
		t.Fatal(err)
	}
	global := NewGlobalMCPServerServiceServer(store, NewMCPServerServiceServer(store))
	if _, err := global.InstallGlobalMCPServer(ctx, connect.NewRequest(&agentsv1.InstallGlobalMCPServerRequest{Id: "lost"})); connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "enter them again") {
		t.Errorf("installing an unreadable preset: %v", err)
	}
}
