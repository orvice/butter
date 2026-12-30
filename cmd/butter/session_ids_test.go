package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	"go.orx.me/apps/butter/internal/testsupport/s3fake"
)

// API tokens name their sessions themselves and all run as the same user, so
// two workspaces come up with the same session and thread IDs.
func TestSessionIDsBelongToTheWorkspace(t *testing.T) {
	admin := launch(t, configure(t, s3fake.New(t).URL(), object{"outbound": object{"allow": []string{"127.0.0.1"}}}))
	admin.ready(t)
	admin.login(t)
	model := openaifake.New(t)
	answer(model, "fine")

	const session = `"app_name":"api","user_id":"api","session_id":"main"`
	const thread = "/api/agui/the-agent/threads/main/messages"
	names := []string{"alice", "bob"}
	tokens, owners := map[string]*server{}, map[string]*party{}
	for _, name := range names {
		p := newParty(t, admin, name)
		p.must(t, "ModelProviderService/CreateModelProvider", `{"model_provider":{"name":"model","type":"openai","base_url":"`+model.URL()+`","api_key":"k","models":[{"name":"model-a"}]}}`)
		p.must(t, "AgentService/CreateAgent", `{"agent":{"name":"the-agent","agent_id":"the-agent","type":"AGENT_TYPE_LLM","enable_agui":true,"config":{"model":"model-a","instruction":"x"}}}`)
		owners[name] = p
		tokens[name] = p.as(at(t, p.must(t, "APITokenService/CreateAPIToken", `{"name":"app"}`), "secret"), "")
	}
	for _, turn := range []string{"first", "second"} {
		for _, name := range names {
			tokens[name].must(t, "AgentService/InvokeAgent", fmt.Sprintf(`{"agent_id":"the-agent","input":"%s of %s",%s}`, turn, name, session))
			got := tokens[name].send(t, http.MethodPost, "/api/agui/the-agent", fmt.Sprintf(`{"threadId":"main","runId":"%s","messages":[{"id":"1","role":"user","content":"%s of %s"}]}`, turn, turn, name), "application/json")
			if !strings.Contains(got, "RUN_FINISHED") {
				t.Fatalf("the %s run of %s's thread: %.300s", turn, name, got)
			}
		}
	}

	conversations := func(s *server) map[string]string {
		return map[string]string{
			"session": s.rpc(t, "SessionService/GetSession", "{"+session+"}"),
			"thread":  s.send(t, http.MethodGet, thread, "", ""),
		}
	}
	only := func(s *server, name, other string) {
		t.Helper()
		for what, got := range conversations(s) {
			if !strings.Contains(got, "first of "+name) || !strings.Contains(got, "second of "+name) || strings.Contains(got, other) {
				t.Errorf("%s of %s: %s", what, name, got)
			}
		}
	}
	only(tokens["alice"], "alice", "bob")
	only(tokens["bob"], "bob", "alice")

	// A global admin reaches the session of the workspace they name, and has to
	// name one while there are several. What they are shown there is what a
	// request from there means.
	for _, name := range names {
		listed, _ := admin.as(admin.token, owners[name].workspace).must(t, "SessionService/ListSessions", `{"page_size":50}`)["sessions"].([]any)
		if len(listed) != 2 {
			t.Errorf("an admin in the workspace of %s is shown %d sessions, want 2", name, len(listed))
		}
		for _, one := range listed {
			if ws := at(t, one, "workspace_id"); ws != owners[name].workspace {
				t.Errorf("an admin in the workspace of %s is shown a session of %s", name, ws)
			}
		}
		if got := admin.as(admin.token, owners[name].workspace).rpc(t, "SessionService/GetSession", "{"+session+"}"); !strings.Contains(got, "first of "+name) {
			t.Errorf("an admin in the workspace of %s: %.300s", name, got)
		}
	}
	nowhere, elsewhere := admin.as(admin.token, ""), admin.as(admin.token, admin.workspace)
	for what, got := range map[string]string{
		"reading without a workspace":  nowhere.rpc(t, "SessionService/GetSession", "{"+session+"}"),
		"deleting without a workspace": nowhere.rpc(t, "SessionService/DeleteSession", "{"+session+"}"),
		"reading from elsewhere":       elsewhere.rpc(t, "SessionService/GetSession", "{"+session+"}"),
	} {
		if !strings.Contains(got, "failed_precondition") || !strings.Contains(got, "X-Workspace-ID") {
			t.Errorf("%s one of several sessions: %.300s", what, got)
		}
	}

	// Deleting twice does not go on to the session of another workspace.
	inAlices := admin.as(admin.token, owners["alice"].workspace)
	inAlices.must(t, "SessionService/DeleteSession", "{"+session+"}")
	for _, s := range []*server{inAlices, elsewhere} {
		if got := s.rpc(t, "SessionService/DeleteSession", "{"+session+"}"); !strings.Contains(got, "not_found") {
			t.Errorf("deleting where there is no such session: %.300s", got)
		}
	}
	tokens["alice"].must(t, "SessionService/DeleteSession", `{"app_name":"agui","user_id":"agui-user","session_id":"agui-main"}`)
	only(tokens["bob"], "bob", "alice")
	for what, got := range conversations(tokens["alice"]) {
		if strings.Contains(got, "of alice") || strings.Contains(got, "of bob") {
			t.Errorf("the deleted %s: %s", what, got)
		}
	}
	for _, s := range []*server{nowhere, elsewhere} {
		if got := s.rpc(t, "SessionService/GetSession", "{"+session+"}"); !strings.Contains(got, "first of bob") {
			t.Errorf("an admin elsewhere, with one session left: %.300s", got)
		}
	}
}
