package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/ent"
	entresource "go.orx.me/apps/butter/internal/ent/configresource"
	storage "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/config/postgres"
	"go.orx.me/apps/butter/internal/repo/cryptokey"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func secretServer(id string) *agentsv1.MCPServer {
	return &agentsv1.MCPServer{
		Id: id, Name: "Server " + id, Url: "https://mcp.example.com/mcp/TOPSECRET", Headers: map[string]string{"Authorization": "TOPSECRET"},
		Auth: &agentsv1.MCPServerAuth{Oauth2: &agentsv1.MCPServerOAuth2Config{ClientId: "client", ClientSecret: "TOPSECRET", Resource: "https://mcp.example.com/mcp/TOPSECRET"}},
	}
}

// dump returns everything config_resources holds.
func dump(t *testing.T, db *sql.DB) string {
	t.Helper()
	var text string
	if err := db.QueryRowContext(t.Context(), `SELECT COALESCE(string_agg(r::text, E'\n' ORDER BY id), '') FROM config_resources r`).Scan(&text); err != nil {
		t.Fatal(err)
	}
	return text
}

// olderVersion stores srv as a version does that has never heard of sealing.
func olderVersion(t *testing.T, client *ent.Client, kind, workspaceID string, srv *agentsv1.MCPServer) {
	t.Helper()
	spec, err := storage.EncodeSpec(srv)
	if err != nil {
		t.Fatal(err)
	}
	n, err := client.ConfigResource.Update().Where(entresource.Kind(kind), entresource.WorkspaceID(workspaceID), entresource.Key(srv.GetId())).SetSpec(spec).Save(t.Context())
	if err == nil && n == 0 {
		err = client.ConfigResource.Create().SetKind(kind).SetWorkspaceID(workspaceID).SetKey(srv.GetId()).SetSpec(spec).Exec(t.Context())
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestCredentialsAreSealed(t *testing.T) {
	client, db := pgtest.New(t)
	store := postgres.New(client, secretbox.NewKeyring(cryptokeymemory.New()))
	_, err := store.CreateMCPServer(t.Context(), "ws", secretServer("a"))
	_, err2 := store.CreateGlobalMCPServer(t.Context(), secretServer("preset"))
	_, err3 := store.UpdateMCPServer(t.Context(), "ws", secretServer("a"))
	_, err4 := store.UpdateGlobalMCPServer(t.Context(), secretServer("preset"))
	if err := errors.Join(err, err2, err3, err4); err != nil {
		t.Fatal(err)
	}
	got := dump(t, db)
	if strings.Contains(got, "TOPSECRET") || strings.Contains(got, "mcp.example.com") {
		t.Errorf("a credential can be read in the database: %s", got)
	}
	if !strings.Contains(got, "Server a") {
		t.Errorf("the rest cannot: %s", got)
	}
}

// What cannot be sealed is not stored.
func TestNothingIsStoredWithoutAKey(t *testing.T) {
	client, db := pgtest.New(t)
	store := postgres.New(client, nil)
	if _, err := store.CreateMCPServer(t.Context(), "ws", secretServer("a")); err == nil || dump(t, db) != "" {
		t.Errorf("Create: %v, and stored %q", err, dump(t, db))
	}
}

func TestSealCredentials(t *testing.T) {
	client, db := pgtest.New(t)
	keys := cryptokeymemory.New()
	pod := func() *postgres.Store { return postgres.New(client, secretbox.NewKeyring(keys)) }
	store := pod()
	for _, id := range []string{"a", "b", "c"} {
		olderVersion(t, client, "mcp_server", "ws", secretServer(id))
	}
	olderVersion(t, client, "global_mcp_server", "", secretServer("preset"))
	if _, err := store.CreateModelProvider(t.Context(), "ws", &agentsv1.ModelProvider{Name: "model", ApiKey: "k"}); err != nil {
		t.Fatal(err)
	}
	same := func(when string) {
		t.Helper()
		servers, err := store.ListMCPServers(t.Context(), "ws")
		if err != nil || len(servers) != 3 {
			t.Fatalf("%s: %v, %v", when, servers, err)
		}
		for i, id := range []string{"a", "b", "c"} {
			if !proto.Equal(servers[i], secretServer(id)) {
				t.Errorf("%s: %v", when, servers[i])
			}
		}
		if preset, err := store.GetGlobalMCPServer(t.Context(), "preset"); err != nil || !proto.Equal(preset, secretServer("preset")) {
			t.Errorf("%s: %v, %v", when, preset, err)
		}
	}
	same("before") // a Pod reads what it has not sealed yet

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := pod().SealCredentials(context.Background()); err != nil {
				t.Errorf("SealCredentials: %v", err)
			}
		})
	}
	wg.Wait()
	same("after")
	sealed := dump(t, db)
	if strings.Contains(sealed, "TOPSECRET") {
		t.Errorf("a credential can still be read: %s", sealed)
	}
	if err := store.SealCredentials(t.Context()); err != nil || dump(t, db) != sealed {
		t.Errorf("doing it again changed something: %v", err)
	}
}

// During an upgrade, Pods of the older version go on editing. They do not see the
// credentials and leave the new column alone.
func TestAnOlderVersionEditsASealedServer(t *testing.T) {
	client, db := pgtest.New(t)
	store := postgres.New(client, secretbox.NewKeyring(cryptokeymemory.New()))
	if _, err := store.CreateMCPServer(t.Context(), "ws", secretServer("a")); err != nil {
		t.Fatal(err)
	}
	edited := &agentsv1.MCPServer{Id: "a", Name: "Edited", Url: "https://elsewhere.example/mcp"}
	olderVersion(t, client, "mcp_server", "ws", edited)
	check := func(when string) {
		t.Helper()
		// The old header would go to the new address.
		if got, err := store.GetMCPServer(t.Context(), "ws", "a"); err != nil || !proto.Equal(got, edited) {
			t.Errorf("%s: %v, %v, want %v", when, got, err, edited)
		}
	}
	check("before sealing")
	if ran, err := storage.NewJanitor(db, store.SealTask()).RunOnce(t.Context()); err != nil || !ran {
		t.Fatal(ran, err)
	}
	check("after sealing")
	if got := dump(t, db); strings.Contains(got, "elsewhere.example") {
		t.Errorf("the edit was not sealed: %s", got)
	}
}

// keys can be out of reach.
type unreachable struct{ cryptokey.Repository }

func (unreachable) EnsureActive(context.Context, func() (cryptokey.MasterKey, error)) (cryptokey.MasterKey, error) {
	return cryptokey.MasterKey{}, errors.New("the database is away")
}

func TestACredentialThatCannotBeOpened(t *testing.T) {
	client, _ := pgtest.New(t)
	if _, err := postgres.New(client, secretbox.NewKeyring(cryptokeymemory.New())).CreateMCPServer(t.Context(), "ws", secretServer("a")); err != nil {
		t.Fatal(err)
	}
	// For the moment: nobody must take the server for one without credentials.
	if got, err := postgres.New(client, secretbox.NewKeyring(unreachable{})).ListMCPServersAcrossWorkspaces(t.Context()); err == nil {
		t.Errorf("without the keys: %v", got)
	}
	// For good: the others still load, and this one can get new ones or be deleted.
	store := postgres.New(client, secretbox.NewKeyring(cryptokeymemory.New()))
	if _, err := store.CreateMCPServer(t.Context(), "ws", secretServer("b")); err != nil {
		t.Fatal(err)
	}
	servers, err := store.ListMCPServersAcrossWorkspaces(t.Context())
	if err != nil || len(servers) != 2 {
		t.Fatalf("with other keys: %v, %v", servers, err)
	}
	if lost := servers[0]; lost.GetName() != "Server a" || lost.GetUrl() != "" || len(lost.GetHeaders()) > 0 || lost.GetAuth().GetOauth2().GetClientSecret() != "" {
		t.Errorf("the server without its credentials = %v", lost)
	}
	if kept := servers[1]; kept.GetUrl() != secretServer("b").GetUrl() {
		t.Errorf("the other server = %v", kept)
	}
	if err := store.SealCredentials(t.Context()); err != nil {
		t.Errorf("SealCredentials: %v", err)
	}
	if _, err := store.UpdateMCPServer(t.Context(), "ws", secretServer("a")); err != nil {
		t.Errorf("new credentials: %v", err)
	}
	if got, err := store.GetMCPServer(t.Context(), "ws", "a"); err != nil || got.GetUrl() == "" {
		t.Errorf("after that: %v, %v", got, err)
	}
	if err := store.DeleteMCPServer(t.Context(), "ws", "a"); err != nil {
		t.Errorf("Delete: %v", err)
	}
}
