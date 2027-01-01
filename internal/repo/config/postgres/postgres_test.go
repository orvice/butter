package postgres_test

import (
	"reflect"
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/repo/config/postgres"
	"go.orx.me/apps/butter/internal/repo/config/repotest"
	cryptokeypostgres "go.orx.me/apps/butter/internal/repo/cryptokey/postgres"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func newStore(t *testing.T) *postgres.Store {
	client, _ := pgtest.New(t)
	return postgres.New(client, secretbox.NewKeyring(cryptokeypostgres.New(client)))
}

func TestAgentRepositoryConformance(t *testing.T) {
	repotest.RunAgents(t, func(t *testing.T) configrepo.AgentRepository { return newStore(t) })
}

func TestModelGroupRepositoryConformance(t *testing.T) {
	repotest.RunModelGroups(t, func(t *testing.T) configrepo.ModelGroupRepository { return newStore(t) })
}

func TestModelProviderRepositoryConformance(t *testing.T) {
	repotest.RunModelProviders(t, func(t *testing.T) configrepo.ModelProviderRepository { return newStore(t) })
}

func TestResourceRepositoriesConformance(t *testing.T) {
	repotest.RunResources(t, func(t *testing.T) repotest.Resources { return newStore(t) })
}

// PostgreSQL moves a row it updates, so without an explicit order an edit
// would reshuffle the dashboard's lists.
func TestListsKeepTheCreationOrder(t *testing.T) {
	ctx := t.Context()
	store := newStore(t)
	want := []string{"c", "a", "b"}
	for _, id := range want {
		if _, err := store.CreateAgent(ctx, "ws", &agentsv1.Agent{AgentId: id, Name: id}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.CreateMCPServer(ctx, "ws", &agentsv1.MCPServer{Id: id}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.UpdateAgent(ctx, "ws", &agentsv1.Agent{AgentId: "c", Name: "renamed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateMCPServer(ctx, "ws", &agentsv1.MCPServer{Id: "c", Name: "renamed"}); err != nil {
		t.Fatal(err)
	}
	agents, err := store.ListAgents(ctx, "ws")
	if err != nil {
		t.Fatal(err)
	}
	servers, err := store.ListMCPServers(ctx, "ws")
	if err != nil {
		t.Fatal(err)
	}
	gotAgents, gotServers := []string{}, []string{}
	for i := range agents {
		gotAgents = append(gotAgents, agents[i].GetAgentId())
	}
	for i := range servers {
		gotServers = append(gotServers, servers[i].GetId())
	}
	if !reflect.DeepEqual(gotAgents, want) || !reflect.DeepEqual(gotServers, want) {
		t.Errorf("agents %v and servers %v, want %v", gotAgents, gotServers, want)
	}
}
