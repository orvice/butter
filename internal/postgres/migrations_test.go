package postgres_test

import (
	"os"
	"testing"

	"github.com/pressly/goose/v3"

	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	configpostgres "go.orx.me/apps/butter/internal/repo/config/postgres"
	mcpoauthpostgres "go.orx.me/apps/butter/internal/repo/mcpoauth/postgres"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// An MCP connection from before server_address belongs to the address its server
// has at the time of the migration.
func TestMigrationOfMCPConnections(t *testing.T) {
	db := pgtest.NewDB(t)
	before, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := before.UpTo(t.Context(), 20261230045639); err != nil {
		t.Fatal(err)
	}
	client := postgres.NewClient(db)
	var servers configrepo.MCPServerRepository = configpostgres.New(client)
	want := map[string]string{
		"https://mcp.example.com/mcp?url=x":           "https://mcp.example.com",
		"http://MCP.example.com:8080":                 "http://MCP.example.com:8080",
		"https://user:p@ss@mcp.example.com:443/a@b/c": "https://mcp.example.com:443",
		"https://[2001:db8::1]:8443/mcp":              "https://[2001:db8::1]:8443",
		"https://mcp.example.com?key=k":               "https://mcp.example.com",
	}
	connect := func(workspaceID, id string) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), `INSERT INTO mcp_oauth_connections
			(workspace_id, server_id, user_id, state, client_id, encrypted_client_secret, authorization_url, token_url, resource, encrypted_token, last_error, reauthorization_required, created_at, updated_at)
			VALUES ($1, $2, '', 0, '', '', '', '', '', 'sealed', '', false, now(), now())`, workspaceID, id); err != nil {
			t.Fatal(err)
		}
	}
	for url := range want {
		if _, err := servers.CreateMCPServer(t.Context(), "ws", &agentsv1.MCPServer{
			Id: url, Name: `a "url":"https://evil.example" name` + "\x00", Url: url,
			Headers: map[string]string{"url": "https://evil.example"}, Metadata: map[string]string{"url": "https://evil.example"},
		}); err != nil {
			t.Fatal(err)
		}
		connect("ws", url)
		connect("another", url) // has no such server
	}
	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	connections := mcpoauthpostgres.New(client)
	for url, address := range want {
		if c, err := connections.Get(t.Context(), "ws", url); err != nil || c.ServerAddress != address {
			t.Errorf("the connection of %s = %+v, %v, want the address %s", url, c, err, address)
		}
		if c, err := connections.Get(t.Context(), "another", url); err != nil || c.ServerAddress != "" {
			t.Errorf("a connection without a server = %+v, %v", c, err)
		}
	}
}
