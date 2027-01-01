package repotest

import (
	"context"
	"errors"
	"maps"
	"testing"

	"google.golang.org/protobuf/proto"

	configrepo "go.orx.me/apps/butter/internal/repo/config"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Resources is every config repository but the agents', whose contract is
// RunAgents.
type Resources interface {
	configrepo.GlobalMCPServerRepository
	configrepo.MCPServerRepository
	configrepo.RemoteAgentRepository
	configrepo.DaemonRuntimeRepository
	configrepo.ChannelRepository
	configrepo.ModelProviderRepository
	configrepo.ModelGroupRepository
	configrepo.NotifyGroupRepository
}

// crud is one kind of resource, reached through its own repository methods.
type crud[M proto.Message] struct {
	list   func(ctx context.Context, workspaceID string) ([]M, error)
	get    func(ctx context.Context, workspaceID, key string) (M, error)
	create func(ctx context.Context, workspaceID string, m M) (M, error)
	update func(ctx context.Context, workspaceID string, m M) (M, error)
	delete func(ctx context.Context, workspaceID, key string) error
	all    func(ctx context.Context) ([]M, error)
	// make builds a resource with the given key, workspace and text.
	make func(key, workspaceID, text string) M
	key  func(M) string
}

// RunResources holds every kind of resource to the same contract.
func RunResources(t *testing.T, factory func(t *testing.T) Resources) {
	t.Run("MCPServers", func(t *testing.T) {
		r := factory(t)
		runCRUD(t, crud[*agentsv1.MCPServer]{
			r.ListMCPServers, r.GetMCPServer, r.CreateMCPServer, r.UpdateMCPServer, r.DeleteMCPServer, r.ListMCPServersAcrossWorkspaces,
			func(key, ws, text string) *agentsv1.MCPServer {
				return &agentsv1.MCPServer{Id: key, WorkspaceId: ws, Name: text}
			}, (*agentsv1.MCPServer).GetId,
		})
	})
	t.Run("MCPServerCredentials", func(t *testing.T) {
		r := factory(t)
		server := func(url, secret string, headers map[string]string) *agentsv1.MCPServer {
			return &agentsv1.MCPServer{
				Id: "srv", WorkspaceId: "ws", Name: "Server", Url: url, Headers: headers, Metadata: map[string]string{"note": "x"},
				Auth: &agentsv1.MCPServerAuth{Type: agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2, Oauth2: &agentsv1.MCPServerOAuth2Config{
					ClientId: "client", ClientSecret: secret, TokenUrl: "https://auth.example.com/token",
				}},
			}
		}
		for i, want := range []*agentsv1.MCPServer{
			server("https://mcp.example.com/mcp/KEY?key=KEY", "SECRET", map[string]string{"Authorization": "Bearer TOKEN", "X-Empty": ""}),
			server("https://mcp.example.com/v2", "ANOTHER", map[string]string{"X-Key": "KEY"}),
			server("https://mcp.example.com/v3", "", nil),
			{Id: "srv", WorkspaceId: "ws", Name: "Plain", Url: "https://mcp.example.com/v4"},
		} {
			given := proto.Clone(want).(*agentsv1.MCPServer)
			store := r.UpdateMCPServer
			if i == 0 {
				store = r.CreateMCPServer
			}
			stored, err := store(t.Context(), "ws", given)
			if err != nil || !proto.Equal(stored, want) || !proto.Equal(given, want) {
				t.Fatalf("stored %v, %v, and left %v, want %v", stored, err, given, want)
			}
			got, err := r.GetMCPServer(t.Context(), "ws", "srv")
			if err != nil || !proto.Equal(got, want) {
				t.Errorf("Get = %v, %v, want %v", got, err, want)
			}
			all, err := r.ListMCPServersAcrossWorkspaces(t.Context())
			if err != nil || len(all) != 1 || !proto.Equal(all[0], want) {
				t.Errorf("List = %v, %v, want %v", all, err, want)
			}
		}
	})
	t.Run("RemoteAgents", func(t *testing.T) {
		r := factory(t)
		runCRUD(t, crud[*agentsv1.RemoteAgent]{
			r.ListRemoteAgents, r.GetRemoteAgent, r.CreateRemoteAgent, r.UpdateRemoteAgent, r.DeleteRemoteAgent, r.ListRemoteAgentsAcrossWorkspaces,
			func(key, ws, text string) *agentsv1.RemoteAgent {
				return &agentsv1.RemoteAgent{Id: key, WorkspaceId: ws, Name: text}
			}, (*agentsv1.RemoteAgent).GetId,
		})
	})
	t.Run("DaemonRuntimes", func(t *testing.T) {
		r := factory(t)
		runCRUD(t, crud[*agentsv1.DaemonRuntime]{
			r.ListDaemonRuntimes, r.GetDaemonRuntime, r.CreateDaemonRuntime, r.UpdateDaemonRuntime, r.DeleteDaemonRuntime, r.ListDaemonRuntimesAcrossWorkspaces,
			func(key, ws, text string) *agentsv1.DaemonRuntime {
				return &agentsv1.DaemonRuntime{Id: key, WorkspaceId: ws, Name: text}
			}, (*agentsv1.DaemonRuntime).GetId,
		})
	})
	t.Run("Channels", func(t *testing.T) {
		r := factory(t)
		runCRUD(t, crud[*agentsv1.AgentChannel]{
			r.ListChannels, r.GetChannel, r.CreateChannel, r.UpdateChannel, r.DeleteChannel, r.ListChannelsAcrossWorkspaces,
			func(key, ws, text string) *agentsv1.AgentChannel {
				return &agentsv1.AgentChannel{Name: key, WorkspaceId: ws, AgentName: text}
			}, (*agentsv1.AgentChannel).GetName,
		})
	})
	t.Run("ModelProviders", func(t *testing.T) {
		r := factory(t)
		runCRUD(t, crud[*agentsv1.ModelProvider]{
			r.ListModelProviders, r.GetModelProvider, r.CreateModelProvider, r.UpdateModelProvider, r.DeleteModelProvider, r.ListModelProvidersAcrossWorkspaces,
			func(key, ws, text string) *agentsv1.ModelProvider {
				return &agentsv1.ModelProvider{Name: key, WorkspaceId: ws, Type: text}
			}, (*agentsv1.ModelProvider).GetName,
		})
	})
	t.Run("ModelGroups", func(t *testing.T) {
		r := factory(t)
		runCRUD(t, crud[*agentsv1.ModelGroup]{
			r.ListModelGroups, r.GetModelGroup, r.CreateModelGroup, r.UpdateModelGroup, r.DeleteModelGroup, r.ListModelGroupsAcrossWorkspaces,
			func(key, ws, text string) *agentsv1.ModelGroup {
				return &agentsv1.ModelGroup{GroupId: key, WorkspaceId: ws, Name: text}
			}, (*agentsv1.ModelGroup).GetGroupId,
		})
	})
	t.Run("NotifyGroups", func(t *testing.T) {
		r := factory(t)
		runCRUD(t, crud[*agentsv1.NotifyGroup]{
			r.ListNotifyGroups, r.GetNotifyGroup, r.CreateNotifyGroup, r.UpdateNotifyGroup, r.DeleteNotifyGroup, r.ListNotifyGroupsAcrossWorkspaces,
			func(key, ws, text string) *agentsv1.NotifyGroup {
				return &agentsv1.NotifyGroup{Name: key, WorkspaceId: ws, Metadata: map[string]string{"note": text}}
			}, (*agentsv1.NotifyGroup).GetName,
		})
	})

	t.Run("GlobalMCPServers", func(t *testing.T) {
		r := factory(t)
		ctx := t.Context()
		// A workspace's server and a global one may share an ID.
		if _, err := r.CreateMCPServer(ctx, "ws", &agentsv1.MCPServer{Id: "a", Name: "the workspace's"}); err != nil {
			t.Fatal(err)
		}
		want := &agentsv1.MCPServer{Id: "a", Name: "global"}
		if got, err := r.CreateGlobalMCPServer(ctx, &agentsv1.MCPServer{Id: "a", Name: "global", WorkspaceId: "ignored"}); err != nil || !proto.Equal(got, want) {
			t.Fatalf("create = %v, %v, want %v", got, err, want)
		}
		if _, err := r.CreateGlobalMCPServer(ctx, want); !errors.Is(err, configrepo.ErrAlreadyExists) {
			t.Errorf("creating it twice: err = %v, want ErrAlreadyExists", err)
		}
		want.Name = "renamed"
		if got, err := r.UpdateGlobalMCPServer(ctx, want); err != nil || !proto.Equal(got, want) {
			t.Errorf("update = %v, %v, want %v", got, err, want)
		}
		if got, err := r.GetGlobalMCPServer(ctx, "a"); err != nil || !proto.Equal(got, want) {
			t.Errorf("get = %v, %v, want %v", got, err, want)
		}
		if got, err := r.ListGlobalMCPServers(ctx); err != nil || len(got) != 1 || !proto.Equal(got[0], want) {
			t.Errorf("list = %v, %v, want only %v", got, err, want)
		}
		if got, err := r.ListMCPServersAcrossWorkspaces(ctx); err != nil || len(got) != 1 || got[0].GetWorkspaceId() != "ws" {
			t.Errorf("the workspaces' servers = %v, %v, want only that of ws", got, err)
		}
		if err := r.DeleteGlobalMCPServer(ctx, "a"); err != nil {
			t.Errorf("delete: %v", err)
		}
		_, get := r.GetGlobalMCPServer(ctx, "a")
		_, update := r.UpdateGlobalMCPServer(ctx, want)
		for name, err := range map[string]error{"get": get, "update": update, "delete": r.DeleteGlobalMCPServer(ctx, "a")} {
			if !errors.Is(err, configrepo.ErrNotFound) {
				t.Errorf("%s after the delete: err = %v, want ErrNotFound", name, err)
			}
		}
		if got, err := r.GetMCPServer(ctx, "ws", "a"); err != nil || got.GetName() != "the workspace's" {
			t.Errorf("the workspace's server = %v, %v", got, err)
		}
	})
}

func runCRUD[M proto.Message](t *testing.T, r crud[M]) {
	ctx := t.Context()
	// contents maps each key to its text; order is not part of the contract.
	contents := func(list []M, err error) map[string]string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, m := range list {
			for _, ws := range []string{"ws1", "ws2"} {
				for _, text := range []string{"one", "two", "changed\x00text"} {
					if proto.Equal(m, r.make(r.key(m), ws, text)) {
						out[ws+"/"+r.key(m)] = text
					}
				}
			}
		}
		if len(out) != len(list) {
			t.Fatalf("unexpected resources in %v", list)
		}
		return out
	}
	expect := func(what string, got, want map[string]string) {
		t.Helper()
		if !maps.Equal(got, want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	add := func(ws, key, text string) {
		t.Helper()
		want := r.make(key, ws, text)
		// The workspace comes from the call, whatever the message says.
		if got, err := r.create(ctx, ws, r.make(key, "ignored", text)); err != nil || !proto.Equal(got, want) {
			t.Fatalf("create %s/%s = %v, %v, want %v", ws, key, got, err, want)
		}
	}
	add("ws1", "a", "one")
	add("ws1", "b", "one")
	add("ws2", "a", "two")
	// The key and workspace are separate: "ws1:a" is no way to reach ws1's a.
	if _, err := r.get(ctx, "", "ws1:a"); !errors.Is(err, configrepo.ErrNotFound) {
		t.Errorf("get by a joined key: err = %v, want ErrNotFound", err)
	}

	if _, err := r.create(ctx, "ws1", r.make("a", "", "two")); !errors.Is(err, configrepo.ErrAlreadyExists) {
		t.Errorf("a taken key: err = %v, want ErrAlreadyExists", err)
	}
	want := r.make("a", "ws1", "changed\x00text")
	if got, err := r.update(ctx, "ws1", r.make("a", "ignored", "changed\x00text")); err != nil || !proto.Equal(got, want) {
		t.Errorf("update = %v, %v, want %v", got, err, want)
	}
	if got, err := r.get(ctx, "ws1", "a"); err != nil || !proto.Equal(got, want) {
		t.Errorf("get = %v, %v, want %v", got, err, want)
	}
	expect("list ws1", contents(r.list(ctx, "ws1")), map[string]string{"ws1/a": "changed\x00text", "ws1/b": "one"})
	expect("list ws3", contents(r.list(ctx, "ws3")), map[string]string{})
	expect("list all", contents(r.all(ctx)), map[string]string{"ws1/a": "changed\x00text", "ws1/b": "one", "ws2/a": "two"})

	if err := r.delete(ctx, "ws1", "a"); err != nil {
		t.Errorf("delete: %v", err)
	}
	_, get := r.get(ctx, "ws1", "a")
	_, update := r.update(ctx, "ws1", want)
	for name, err := range map[string]error{"get": get, "update": update, "delete": r.delete(ctx, "ws1", "a")} {
		if !errors.Is(err, configrepo.ErrNotFound) {
			t.Errorf("%s after the delete: err = %v, want ErrNotFound", name, err)
		}
	}
	expect("what is left", contents(r.all(ctx)), map[string]string{"ws1/b": "one", "ws2/a": "two"})
}
