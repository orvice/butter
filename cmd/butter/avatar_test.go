package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/repo/avatar"
	"go.orx.me/apps/butter/internal/testsupport/s3fake"
)

// avatar uploads a PNG to one of the routes for avatars.
func (s *server) avatar(t *testing.T, route string) string {
	t.Helper()
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	check(t, form.WriteField("content_type", "image/png"))
	part, err := form.CreateFormFile("file", "icon.png")
	check(t, err)
	_, err = part.Write([]byte("\x89PNG\r\n\x1a\n"))
	check(t, err)
	check(t, form.Close())
	return s.send(t, http.MethodPost, "/api/uploads/avatar"+route, body.String(), form.FormDataContentType())
}

// mustAvatar returns the key and the address of the picture.
func (s *server) mustAvatar(t *testing.T, route string) (key, address string) {
	t.Helper()
	got := s.avatar(t, route)
	if !strings.HasPrefix(got, "200 ") {
		t.Fatalf("avatar%s: %s", route, got)
	}
	var result map[string]any
	check(t, json.Unmarshal([]byte(got[4:]), &result))
	return at(t, result, "key"), at(t, result, "url")
}

// A member can upload an icon for any ID, as the agent may not exist yet. However many
// they upload, only few that nothing shows are kept, and what is shown always is.
func TestAvatarsAreBounded(t *testing.T) {
	objects := s3fake.New(t)
	cfg := configure(t, objects.URL(), object{"static": object{"s3_bucket": "main", "key_prefix": "static", "cdn_base_url": "https://cdn.example.com"}})
	admin := launch(t, cfg)
	admin.ready(t)
	admin.login(t)
	db := openPostgres(t, cfg)
	alice, bob := newParty(t, admin, "alice"), newParty(t, admin, "bob")

	kept := func(workspaceID, userID string) []string {
		t.Helper()
		return column(t, db, `SELECT id FROM avatars WHERE workspace_id = $1 AND user_id = $2 AND delete_after IS NULL`, workspaceID, userID)
	}
	for _, p := range []*party{alice, bob} {
		p.must(t, "ModelProviderService/CreateModelProvider", `{"model_provider":{"name":"p","type":"openai","base_url":"https://example.com","api_key":"x","models":[{"name":"m"}]}}`)
	}

	// As the dashboard does it: first the icon, then the agent with its address.
	shown := map[*party][]string{}
	for _, p := range []*party{alice, bob} {
		icon, address := p.mustAvatar(t, "/agent/helper")
		p.must(t, "AgentService/CreateAgent", fmt.Sprintf(`{"agent":{"name":"helper","agent_id":"helper","type":"AGENT_TYPE_LLM","metadata":{"icon_url":%q},"config":{"model":"m"}}}`, address))
		picture, address := p.mustAvatar(t, "")
		p.must(t, "AuthService/UpdateProfile", fmt.Sprintf(`{"display_name":"x","avatar_url":%q}`, address))
		shown[p] = []string{icon, picture}
	}

	for n := range avatar.UnusedKept + 5 {
		bob.mustAvatar(t, fmt.Sprintf("/agent/nobody-%d", n))
		bob.mustAvatar(t, "/agent/helper")
		bob.mustAvatar(t, "")
		bob.mustAvatar(t, "/user/"+bob.user)
	}
	for what, got := range map[string][]string{"bob's workspace": kept(bob.workspace, ""), "bob": kept("", bob.user)} {
		if len(got) != avatar.UnusedKept+1 {
			t.Errorf("%s has %d pictures, want the one that is shown and %d more", what, len(got), avatar.UnusedKept)
		}
	}
	for p, keys := range shown {
		all := append(kept(p.workspace, ""), kept("", p.user)...)
		for _, key := range keys {
			if !slices.Contains(all, key) {
				t.Errorf("%s is shown and was given up", key)
			}
			if len(objects.Keys("bucket", key)) != 1 {
				t.Errorf("%s is not in S3", key)
			}
		}
	}
	// What has no row, or stays although it is not kept, would never be deleted.
	if unknown := column(t, db, `SELECT key FROM unnest($1::text[]) key WHERE NOT EXISTS (SELECT 1 FROM avatars WHERE id = key)`, objects.Keys("bucket", "static/")); len(unknown) > 0 {
		t.Errorf("the database does not know %v", unknown)
	}

	// An icon of an agent that can be restored is still needed.
	bob.must(t, "AgentService/DeleteAgent", `{"agent_id":"helper"}`)
	for range avatar.UnusedKept + 1 {
		bob.mustAvatar(t, "/agent/other")
	}
	if got := kept(bob.workspace, ""); !slices.Contains(got, shown[bob][0]) {
		t.Error("the icon of a deleted agent was given up")
	}

	// Nobody uploads for somebody else.
	intruder := bob.as(bob.token, alice.workspace)
	for _, got := range []string{intruder.avatar(t, "/agent/helper"), bob.avatar(t, "/user/"+alice.user), bob.avatar(t, "/workspace/"+bob.workspace), bob.as(bob.token, "").avatar(t, "/agent/helper")} {
		if !strings.HasPrefix(got, "403 ") {
			t.Errorf("bob gets %s", got)
		}
	}
	if got := kept(alice.workspace, ""); len(got) != 1 {
		t.Errorf("alice's workspace has %v", got)
	}
}

func column(t *testing.T, db *sql.DB, query string, args ...any) (out []string) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), query, args...)
	check(t, err)
	defer rows.Close()
	for rows.Next() {
		var text string
		check(t, rows.Scan(&text))
		out = append(out, text)
	}
	check(t, rows.Err())
	return out
}
