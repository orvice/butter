package postgres_test

import (
	"os"
	"testing"

	"github.com/pressly/goose/v3"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	mcpoauthpostgres "go.orx.me/apps/butter/internal/repo/mcpoauth/postgres"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// An MCP connection from before server_address belongs to the address its server
// had when the user authorized it, as far as that is known.
func TestMigrationOfMCPConnections(t *testing.T) {
	db := pgtest.NewDB(t)
	before, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := before.UpTo(t.Context(), 20261230045639); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"https://mcp.example.com/mcp?url=x":           "https://mcp.example.com",
		"http://MCP.example.com:8080":                 "http://MCP.example.com:8080",
		"https://user:p@ss@mcp.example.com:443/a@b/c": "https://mcp.example.com:443",
		"https://[2001:db8::1]:8443/mcp":              "https://[2001:db8::1]:8443",
		"https://mcp.example.com?key=k":               "https://mcp.example.com",
	}
	// In plain SQL, since the current code may know columns that come later.
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	// store adds a server and a connection whose token was asked for resource.
	store := func(id, url, configured, resource string) {
		t.Helper()
		spec, err := postgres.EncodeSpec(&agentsv1.MCPServer{
			Id: id, Name: `a "url":"https://evil.example" name` + "\x00", Url: url,
			Headers: map[string]string{"url": "https://evil.example"}, Metadata: map[string]string{"url": "https://evil.example"},
			Auth: &agentsv1.MCPServerAuth{Oauth2: &agentsv1.MCPServerOAuth2Config{Resource: configured, ResourceMetadataUrl: "https://evil.example"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO config_resources (kind, workspace_id, key, spec) VALUES ('mcp_server', 'ws', $1, $2)`, id, string(spec))
		exec(`INSERT INTO config_resources (kind, workspace_id, key, spec) VALUES ('remote_agent', 'ws', $1, '{"url":"https://evil.example","resource":"x"}')`, id)
		for _, workspaceID := range []string{"ws", "another"} { // the other one has no such server
			exec(`INSERT INTO mcp_oauth_connections
				(workspace_id, server_id, user_id, state, client_id, encrypted_client_secret, authorization_url, token_url, resource, encrypted_token, last_error, reauthorization_required, created_at, updated_at)
				VALUES ($1, $2, '', 0, '', '', '', '', $3, 'sealed', '', false, now(), now())`, workspaceID, id, resource)
		}
	}
	for url := range want {
		store(url, url, "", url)
	}
	const now = "https://now.example/mcp"
	store("moved", now, "", "https://before.example/mcp")
	store("with a resource", now, "https://resource.example", "https://resource.example")
	store("without one", now, "", "")
	want["moved"], want["with a resource"], want["without one"] = "https://before.example", "https://now.example", "https://now.example"
	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	// It had the URL, and so perhaps a key. Nothing needs it after that.
	if ran, err := postgres.NewJanitor(db, mcpoauthpostgres.CleanupTasks()...).RunOnce(t.Context()); err != nil || !ran {
		t.Fatal(ran, err)
	}
	var left int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM mcp_oauth_connections WHERE resource <> ''`).Scan(&left); err != nil || left > 0 {
		t.Errorf("%d connections still have a resource, %v", left, err)
	}
	connections := mcpoauthpostgres.New(postgres.NewClient(db))
	for id, address := range want {
		if c, err := connections.Get(t.Context(), "ws", id); err != nil || c.ServerAddress != address {
			t.Errorf("the connection of %s = %+v, %v, want the address %s", id, c, err, address)
		}
		if c, err := connections.Get(t.Context(), "another", id); err != nil || c.ServerAddress != "" {
			t.Errorf("a connection without a server = %+v, %v", c, err)
		}
	}
}

// Operations from before agent_id have to be found when their agent is purged.
func TestMigrationOfAgentOperations(t *testing.T) {
	db := pgtest.NewDB(t)
	before, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := before.UpTo(t.Context(), 20270101153502); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"one", "two"} {
		spec, err := postgres.EncodeSpec(&agentsv1.AgentOperation{Id: id, WorkspaceId: "ws", AgentId: "agent " + id, AgentName: `"agentId":"x"`, Error: "\x00", RequestJson: `{"agentId":"y"}`})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), `INSERT INTO agent_operations (workspace_id, operation_id, status, created_at, spec) VALUES ('ws', $1, 1, now(), $2)`, id, string(spec)); err != nil {
			t.Fatal(err)
		}
	}
	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var found int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM agent_operations WHERE agent_id = 'agent ' || operation_id`).Scan(&found); err != nil || found != 2 {
		t.Errorf("%d operations know their agent, %v, want 2", found, err)
	}
}

// The sizes of skills were only in their metadata, which can have anything in it.
func TestMigrationOfSkillSizes(t *testing.T) {
	db := pgtest.NewDB(t)
	before, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := before.UpTo(t.Context(), 20270101162103); err != nil {
		t.Fatal(err)
	}
	skill := &agentsv1.Skill{Name: "pdf", Description: "\x00 " + `"sizeBytes":"1"`, Metadata: map[string]string{"sizeBytes": "2"}, SizeBytes: 345}
	resource := &agentsv1.SkillResource{Path: "a", ContentType: "\x00 " + `"sizeBytes":"1"`, SizeBytes: 6789}
	empty := &agentsv1.SkillResource{Path: "b"}
	insert := func(query string, m proto.Message) {
		t.Helper()
		spec, err := postgres.EncodeSpec(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), query, string(spec)); err != nil {
			t.Fatal(err)
		}
	}
	insert(`INSERT INTO skills (workspace_id, name, spec, created_at) VALUES ('ws', 'pdf', $1, now())`, skill)
	insert(`INSERT INTO skill_resources (skill_id, path, spec, created_at) SELECT id, 'a', $1, now() FROM skills`, resource)
	insert(`INSERT INTO skill_resources (skill_id, path, spec, created_at) SELECT id, 'b', $1, now() FROM skills`, empty)
	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var sizes string
	if err := db.QueryRowContext(t.Context(), `SELECT (SELECT size_bytes FROM skills) || ' ' || (SELECT string_agg(size_bytes::text, ' ' ORDER BY path) FROM skill_resources)`).Scan(&sizes); err != nil || sizes != "345 6789 0" {
		t.Errorf("the sizes are %q, %v", sizes, err)
	}
}
