package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"go.orx.me/apps/butter/internal/testsupport/s3fake"
)

// An upgrade seals what is stored of MCP servers, which then work as before. If the
// keys get lost, the program still starts and says what has to be entered again.
func TestMCPCredentialsAreSealed(t *testing.T) {
	cfg := configure(t, s3fake.New(t).URL(), object{"outbound": object{"allow": []string{"127.0.0.1"}}})
	tools := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	serve := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return tools }, &mcp.StreamableHTTPOptions{Stateless: true})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "THE-KEY" || r.Header.Get("X-Key") != "THE-HEADER" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		serve.ServeHTTP(w, r)
	}))
	t.Cleanup(site.Close)
	start := func() *server {
		s := launch(t, cfg)
		s.ready(t)
		s.login(t)
		return s
	}
	status := func(s *server, id, want string) {
		t.Helper()
		if got := s.rpc(t, "MCPServerService/GetMCPServerStatus", `{"id":"`+id+`"}`); !strings.Contains(got, want) {
			t.Errorf("the status of %s is %s, want %s", id, got, want)
		}
	}
	body := func(id string) string {
		return `{"mcp_server":{"id":"` + id + `","name":"` + id + `","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"` + site.URL + `/mcp?key=THE-KEY","headers":{"X-Key":"THE-HEADER"}}}`
	}

	s := start()
	db := openPostgres(t, cfg)
	stored := func() (text string) {
		t.Helper()
		check(t, db.QueryRow(`SELECT string_agg(r::text, ' ') FROM config_resources r WHERE kind IN ('mcp_server', 'global_mcp_server')`).Scan(&text))
		return text
	}
	sealed := func(when string) {
		t.Helper()
		if got := stored(); strings.Contains(got, "THE-KEY") || strings.Contains(got, "THE-HEADER") {
			t.Errorf("%s, a credential can be read in the database: %s", when, got)
		}
	}
	s.must(t, "MCPServerService/CreateMCPServer", body("new"))
	sealed("after an entry")
	status(s, "new", "STATE_CONNECTED")
	s.stop(t)

	// What an earlier version stored.
	_, err := db.Exec(`INSERT INTO config_resources (kind, workspace_id, key, spec) VALUES ('mcp_server', $1, 'old', $2)`,
		s.workspace, `{"name":"old","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","id":"old","url":"`+site.URL+`/mcp?key=THE-KEY","headers":{"X-Key":"THE-HEADER"},"workspaceId":"`+s.workspace+`"}`)
	check(t, err)
	// Nobody can read this one, but that is no reason not to start.
	_, err = db.Exec(`INSERT INTO config_resources (kind, workspace_id, key, spec) VALUES ('global_mcp_server', '', 'bad', '{"id":"bad","timeoutSeconds":"x"}')`)
	check(t, err)
	s = start()
	sealed("after an upgrade")
	status(s, "old", "STATE_CONNECTED")
	status(s, "new", "STATE_CONNECTED")
	s.stop(t)

	_, err = db.Exec(`DELETE FROM crypto_master_keys`)
	check(t, err)
	s = start()
	status(s, "old", "enter them again")
	s.must(t, "MCPServerService/UpdateMCPServer", body("old"))
	status(s, "old", "STATE_CONNECTED")
	s.must(t, "MCPServerService/DeleteMCPServer", `{"id":"new"}`)
	sealed("after another key")
}
