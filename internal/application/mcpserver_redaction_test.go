package application

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/auth"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	workspacememory "go.orx.me/apps/butter/internal/repo/workspace/memory"
	wsctx "go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// mcpCallers are who may ask for the MCP servers of the workspace w1.
func mcpCallers(t *testing.T) (workspacerepo.Repository, map[string]context.Context) {
	t.Helper()
	workspaces := workspacememory.New()
	if _, err := workspaces.CreateWorkspace(t.Context(), &agentsv1.Workspace{Id: "w1", Name: "w1", Slug: "w1"}); err != nil {
		t.Fatal(err)
	}
	callers := map[string]context.Context{}
	for _, role := range []string{"owner", "admin", "member"} {
		if _, err := workspaces.AddMember(t.Context(), &agentsv1.WorkspaceMember{WorkspaceId: "w1", UserId: role, Role: role}); err != nil {
			t.Fatal(err)
		}
		callers[role] = auth.WithAuthenticated(wsctx.WithID(t.Context(), "w1"), &agentsv1.User{Id: role}, nil)
	}
	callers["api token"] = auth.WithAPIToken(wsctx.WithID(t.Context(), "w1"), "token")
	callers["global admin"] = auth.WithAdmin(wsctx.WithID(t.Context(), "w1"))
	return workspaces, callers
}

func withSecrets(id string) *agentsv1.MCPServer {
	return &agentsv1.MCPServer{
		Id: id, Name: id, Url: "https://mcp.example.com/mcp", Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
		Headers: map[string]string{"X-Api-Key": "abc123"},
		Auth: &agentsv1.MCPServerAuth{Type: agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2, Oauth2: &agentsv1.MCPServerOAuth2Config{
			ClientId: "client", ClientSecret: "do-not-leak",
		}},
	}
}

func TestNobodyReadsStoredMCPCredentials(t *testing.T) {
	workspaces, callers := mcpCallers(t)
	for name, ctx := range callers {
		t.Run(name, func(t *testing.T) {
			repo := configmemory.New()
			svc := NewMCPServerServiceServer(repo)
			svc.SetWorkspaceRepo(workspaces)
			check := func(from string, got *agentsv1.MCPServer, err error) {
				t.Helper()
				if err != nil {
					t.Fatalf("%s: %v", from, err)
				}
				if got.GetHeaders()["X-Api-Key"] != "***" || got.GetAuth().GetOauth2().GetClientSecret() != "***" || got.GetAuth().GetOauth2().GetClientId() != "client" {
					t.Errorf("%s returned %v", from, got)
				}
			}
			created, err := svc.CreateMCPServer(ctx, connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: withSecrets("srv")}))
			check("create", created.Msg.GetMcpServer(), err)
			got, err := svc.GetMCPServer(ctx, connect.NewRequest(&agentsv1.GetMCPServerRequest{Id: "srv"}))
			check("get", got.Msg.GetMcpServer(), err)
			list, err := svc.ListMCPServers(ctx, connect.NewRequest(&agentsv1.ListMCPServersRequest{}))
			check("list", list.Msg.GetMcpServers()[0], err)
			updated, err := svc.UpdateMCPServer(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerRequest{McpServer: withSecrets("srv")}))
			check("update", updated.Msg.GetMcpServer(), err)

			// An older app sends back what it read. That must not cost the credentials.
			if _, err := svc.UpdateMCPServer(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerRequest{McpServer: got.Msg.GetMcpServer()})); connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Errorf("writing *** back: %v", err)
			}
			stored, err := repo.GetMCPServer(ctx, "w1", "srv")
			if err != nil || stored.GetHeaders()["X-Api-Key"] != "abc123" || stored.GetAuth().GetOauth2().GetClientSecret() != "do-not-leak" {
				t.Errorf("stored = %v, %v", stored, err)
			}
		})
	}
}

func TestAServerWithoutAClientSecretShowsNone(t *testing.T) {
	server := withSecrets("srv")
	server.Auth.Oauth2.ClientSecret = ""
	if got := hideMCPCredentials(server).GetAuth().GetOauth2().GetClientSecret(); got != "" {
		t.Errorf("client_secret = %q", got)
	}
	if server.GetHeaders()["X-Api-Key"] != "abc123" {
		t.Error("the server itself was changed")
	}
}

func TestWhoChangesTheRetentionOfGatewayRecords(t *testing.T) {
	workspaces, callers := mcpCallers(t)
	for name, ctx := range callers {
		manages := name != "member" && name != "api token"
		t.Run(name, func(t *testing.T) {
			repo := configmemory.New()
			svc := NewMCPServerServiceServer(repo)
			svc.SetWorkspaceRepo(workspaces)
			days := func() int32 {
				t.Helper()
				stored, err := repo.GetMCPServer(ctx, "w1", "srv")
				if err != nil {
					t.Fatal(err)
				}
				return stored.GetGatewayLogRetentionDays()
			}
			server := withSecrets("srv")
			server.GatewayLogRetentionDays = proto.Int32(1)
			if _, err := svc.CreateMCPServer(ctx, connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: server})); err != nil {
				t.Fatal(err)
			}
			if got := days(); (got == 1) != manages {
				t.Errorf("created with %d days", got)
			}

			server = withSecrets("srv")
			server.GatewayLogRetentionDays = proto.Int32(90)
			if _, err := repo.UpdateMCPServer(ctx, "w1", server); err != nil {
				t.Fatal(err)
			}
			for _, sent := range []*int32{nil, proto.Int32(90), proto.Int32(7), proto.Int32(0)} {
				server := withSecrets("srv")
				server.Name, server.GatewayLogRetentionDays = "renamed", sent
				if _, err := svc.UpdateMCPServer(ctx, connect.NewRequest(&agentsv1.UpdateMCPServerRequest{McpServer: server})); err != nil {
					t.Fatalf("the other settings cannot be changed: %v", err)
				}
				want := int32(90)
				if manages && sent != nil {
					want = *sent
				}
				if got := days(); got != want {
					t.Errorf("sent %v: %d days, want %d", sent, got, want)
				}
			}
		})
	}
	svc := NewMCPServerServiceServer(configmemory.New())
	svc.SetWorkspaceRepo(workspaces)
	for _, days := range []int32{-1, 366} {
		server := withSecrets("srv")
		server.GatewayLogRetentionDays = proto.Int32(days)
		if _, err := svc.CreateMCPServer(callers["owner"], connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: server})); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%d days: %v", days, err)
		}
	}
}

type cleanedKeys struct {
	servers []string
	err     error
}

func (c *cleanedKeys) RemoveServer(_ context.Context, workspaceID, serverID string) error {
	c.servers = append(c.servers, workspaceID+"/"+serverID)
	return c.err
}

func TestANewServerDoesNotInheritGatewayKeys(t *testing.T) {
	_, callers := mcpCallers(t)
	repo := configmemory.New()
	svc := NewMCPServerServiceServer(repo)
	keys := &cleanedKeys{}
	svc.SetGatewayKeys(keys)
	create := func(id string) error {
		_, err := svc.CreateMCPServer(callers["owner"], connect.NewRequest(&agentsv1.CreateMCPServerRequest{McpServer: withSecrets(id)}))
		return err
	}
	if err := create("srv"); err != nil || len(keys.servers) != 1 || keys.servers[0] != "w1/srv" {
		t.Errorf("cleaned %v, %v", keys.servers, err)
	}
	// One that is refused, because it exists, costs the existing one nothing.
	if err := create("srv"); connect.CodeOf(err) != connect.CodeAlreadyExists || len(keys.servers) != 1 {
		t.Errorf("cleaned %v, %v", keys.servers, err)
	}
	if _, err := svc.DeleteMCPServer(callers["owner"], connect.NewRequest(&agentsv1.DeleteMCPServerRequest{Id: "srv"})); err != nil || len(keys.servers) != 2 {
		t.Errorf("after the deletion: cleaned %v, %v", keys.servers, err)
	}
	// If the keys cannot be cleaned, there is no new server to inherit them.
	keys.err = errors.New("the database is gone")
	if err := create("srv"); err == nil {
		t.Error("a server was created whose ID the keys may still name")
	}
	if _, err := repo.GetMCPServer(callers["owner"], "w1", "srv"); err == nil {
		t.Error("the server is there all the same")
	}
	for _, id := range []string{"", "Has-Capitals", "with space", "a/b", "a.b", "名称"} {
		if err := create(id); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("ID %q: %v", id, err)
		}
	}
}
