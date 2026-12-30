package main

import (
	"database/sql"
	"net/http"
	"slices"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// traces lists the tables that hold text, anywhere in a row.
func traces(t *testing.T, db *sql.DB, text string) (tables []string) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' ORDER BY 1`)
	check(t, err)
	defer rows.Close()
	var all []string
	for rows.Next() {
		var name string
		check(t, rows.Scan(&name))
		all = append(all, name)
	}
	check(t, rows.Err())
	for _, table := range all {
		var found bool
		check(t, db.QueryRowContext(t.Context(), `SELECT EXISTS (SELECT 1 FROM `+table+` r WHERE position($1 IN r::text) > 0)`, text).Scan(&found))
		if found {
			tables = append(tables, table)
		}
	}
	return tables
}

// mongoTraces does the same for collections.
func mongoTraces(t *testing.T, db *mongo.Database, text string) (collections []string) {
	t.Helper()
	names, err := db.ListCollectionNames(t.Context(), bson.M{})
	check(t, err)
	for _, name := range names {
		cursor, err := db.Collection(name).Find(t.Context(), bson.M{})
		check(t, err)
		for cursor.Next(t.Context()) {
			if strings.Contains(cursor.Current.String(), text) {
				collections = append(collections, name)
				break
			}
		}
		check(t, cursor.Close(t.Context()))
	}
	return collections
}

// Nothing of a deleted workspace is left, and nobody gets in. That what is
// scheduled or received runs from the rows that are gone is tested elsewhere.
func TestDeletedWorkspace(t *testing.T) {
	scene := newScene(t)
	alice, bob, db := scene.alice, scene.bob, scene.db

	image := strings.Repeat("a", 40<<10)
	alice.send(t, http.MethodPost, "/api/agui/the-agent", `{"threadId":"image","runId":"r","tools":[],"context":[],"state":{},"forwardedProps":{},"messages":[{"id":"1","role":"user","content":[{"type":"text","text":"hi"},{"type":"image","source":{"type":"data","mimeType":"image/png","value":"`+image+`"}}]}]}`, "application/json")

	// Every table for data of workspaces has some of alice's, or finding none of
	// it later would mean nothing.
	rows, err := db.QueryContext(t.Context(), `SELECT table_name FROM information_schema.columns WHERE table_schema = 'public' AND column_name = 'workspace_id'`)
	check(t, err)
	defer rows.Close()
	before := traces(t, db, alice.workspace)
	for rows.Next() {
		var table string
		check(t, rows.Scan(&table))
		if !slices.Contains(before, table) {
			t.Errorf("alice has nothing in %s", table)
		}
	}
	check(t, rows.Err())

	// Bob's things have the names of alice's.
	for range 2 { // an agent needs the model provider, which comes later
		for name, body := range tenantRPCs {
			if creates(name) && !strings.HasPrefix(name, "WorkspaceRepoBinding") {
				bob.rpc(t, name, alice.expand(t, strings.ReplaceAll(body, "$mark", "bobs-own")))
			}
		}
	}
	for name, id := range alice.ids {
		bob.ids[name] = id
	}
	bob.ids["user"], bob.ids["workspace"] = bob.user, bob.workspace
	bobs := bob.view(t)

	token := alice.as(at(t, alice.must(t, "APITokenService/CreateAPIToken", `{"name":"x"}`), "secret"), "")
	daemon := alice.as(at(t, alice.must(t, "DaemonService/CreateDaemonRuntimeToken", `{"daemon_runtime_id":"the-runtime"}`), "secret"), "")

	alice.must(t, "WorkspaceService/DeleteWorkspace", alice.expand(t, `{"id":"$workspace"}`))

	for who, got := range map[string]string{
		"alice":     alice.rpc(t, "AgentService/ListAgents", `{}`),
		"her token": token.rpc(t, "AgentService/ListAgents", `{}`),
		"her agent": token.rpc(t, "AgentService/InvokeAgent", `{"agent_id":"the-agent","input":"hi"}`),
		"the MCP":   alice.as(alice.editor, "").send(t, http.MethodPost, "/api/workspaces/"+alice.workspace+"/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "application/json"),
		"a daemon":  daemon.rpc(t, "DaemonConnectorService/Poll", `{}`),
	} {
		if !strings.HasPrefix(got, "401 ") && !strings.HasPrefix(got, "403 ") {
			t.Errorf("%s still gets in: %.300s", who, got)
		}
	}
	// The record of the deletion remains for a day, the attachments until the
	// janitor's next pass.
	left := append(traces(t, db, alice.workspace), traces(t, db, "of-alice")...)
	left = slices.DeleteFunc(left, func(table string) bool { return table == "workspace_deletions" || table == "adk_blobs" })
	if len(left) > 0 {
		t.Errorf("there is data of the workspace left in %v", left)
	}
	var kept int
	check(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM adk_blobs WHERE delete_after IS NULL`).Scan(&kept))
	if kept > 0 {
		t.Errorf("%d attachments are kept", kept)
	}
	for _, key := range scene.objects.Keys("bucket", "") {
		if strings.Contains(key, alice.workspace) {
			t.Errorf("%s is still in S3", key)
		}
	}
	for name, got := range bob.view(t) {
		if got != bobs[name] {
			t.Errorf("%s answers bob\n%.500s\nand before\n%.500s", name, got, bobs[name])
		}
	}
	if got := bob.rpc(t, "AgentService/InvokeAgent", `{"agent_id":"the-agent","input":"hi"}`); !strings.HasPrefix(got, "200 ") {
		t.Errorf("bob's agent of that name does not run: %.300s", got)
	}
}
