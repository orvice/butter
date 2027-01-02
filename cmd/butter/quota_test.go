package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/testsupport/s3fake"
)

// A limit that is set through one process holds in another with the next request,
// and requests to both at the same time keep to it together.
func TestQuotasAcrossProcesses(t *testing.T) {
	cfg := configure(t, s3fake.New(t).URL(), nil)
	first, second := launch(t, cfg), launch(t, cfg)
	first.ready(t)
	second.ready(t)
	first.login(t)
	user := newParty(t, first, "ann")
	elsewhere := user.as(user.token, user.workspace)
	elsewhere.url = second.url
	servers := []*server{&user.server, elsewhere}

	create := map[string]string{
		"AGENTS":              "AgentService/CreateAgent " + `{"agent":{"name":"%[1]s","agent_id":"%[1]s","type":"AGENT_TYPE_LOOP"}}`,
		"AUTOMATIONS":         "AutomationService/CreateAutomation " + `{"automation":{"name":"%s","trigger":{"type":"AUTOMATION_TRIGGER_TYPE_MANUAL"},"steps":[{"name":"call","type":"AUTOMATION_STEP_TYPE_CALL_WEBHOOK","call_webhook":{"url":"https://example.com"}}]}}`,
		"SKILLS":              "SkillService/CreateSkill " + `{"name":"%[1]s","skill_md":"---\nname: %[1]s\ndescription: x\n---\n"}`,
		"WORKSPACES_PER_USER": "WorkspaceService/CreateWorkspace " + `{"workspace":{"name":"%[1]s","slug":"%[1]s"}}`,
	}
	// What is there can still be changed when a limit is lowered below it.
	change := map[string]string{
		"AGENTS":              "AgentService/UpdateAgent " + `{"agent":{"agent_id":"one-more","type":"AGENT_TYPE_LOOP","description":"changed"}}`,
		"AUTOMATIONS":         "AutomationService/UpdateAutomation " + `{"automation":{"name":"one-more","enabled":true,"trigger":{"type":"AUTOMATION_TRIGGER_TYPE_MANUAL"},"steps":[{"name":"call","type":"AUTOMATION_STEP_TYPE_CALL_WEBHOOK","call_webhook":{"url":"https://example.com/changed"}}]}}`,
		"SKILLS":              "SkillService/UpdateSkill " + `{"name":"one-more","skill_md":"---\nname: one-more\ndescription: changed\n---\n"}`,
		"WORKSPACES_PER_USER": "WorkspaceService/UpdateWorkspace " + fmt.Sprintf(`{"workspace":{"id":%q,"name":"changed","slug":"ann"}}`, user.workspace),
	}
	more := map[string]int{"AGENTS": 1, "AUTOMATIONS": 2, "SKILLS": 3, "WORKSPACES_PER_USER": 4} // so that each has another number
	for resource, request := range create {
		t.Run(resource, func(t *testing.T) {
			name, body, _ := strings.Cut(request, " ")
			limit := func(max int) {
				t.Helper()
				first.must(t, "QuotaAdminService/UpdateQuotaLimits", fmt.Sprintf(`{"limits":[{"resource":"QUOTA_RESOURCE_%s","max":%d}]}`, resource, max))
			}
			try := func(s *server, id string) string { return s.rpc(t, name, fmt.Sprintf(body, id)) }
			limit(0)
			for _, s := range servers {
				if got := try(s, "none"); !strings.HasPrefix(got, "429 ") || !strings.Contains(got, "agents.v1.QuotaExceeded") {
					t.Errorf("with a limit of 0: %s", got)
				}
			}
			limit(4) // of which ann has a workspace already
			answers := make(chan string)
			for i := range 12 {
				go func() { answers <- try(servers[i%2], fmt.Sprintf("x%d", i)) }()
			}
			want := map[string]int{"200": 4, "429": 8}
			if resource == "WORKSPACES_PER_USER" {
				want = map[string]int{"200": 3, "429": 9}
			}
			got := map[string]int{}
			for range 12 {
				answer := <-answers
				got[answer[:3]]++
				if !strings.HasPrefix(answer, "200 ") && !strings.HasPrefix(answer, "429 ") {
					t.Errorf("an answer: %.300s", answer)
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("there are the answers %v, want %v", got, want)
			}
			limit(4 + more[resource])
			for i := range more[resource] {
				if got := try(elsewhere, "one-more"+strings.Repeat("-more", i)); !strings.HasPrefix(got, "200 ") {
					t.Errorf("after the limit was raised: %s", got)
				}
			}
			limit(1)
			name, body, _ = strings.Cut(change[resource], " ")
			if got := elsewhere.rpc(t, name, body); !strings.HasPrefix(got, "200 ") {
				t.Errorf("changing one with more than the limit: %s", got)
			}
		})
	}
	var got []string
	for _, name := range []string{"QuotaService/GetMyUsage", "QuotaService/GetWorkspaceUsage"} {
		for _, usage := range elsewhere.must(t, name, `{}`)["usage"].([]any) {
			if _, ok := create[strings.TrimPrefix(at(t, usage, "limit", "resource"), "QUOTA_RESOURCE_")]; !ok {
				continue
			}
			got = append(got, at(t, usage, "limit", "resource")+" "+at(t, usage, "used"))
		}
	}
	want := []string{"QUOTA_RESOURCE_WORKSPACES_PER_USER 8", "QUOTA_RESOURCE_AGENTS 5", "QUOTA_RESOURCE_AUTOMATIONS 6", "QUOTA_RESOURCE_SKILLS 7"}
	if !slices.Equal(got, want) {
		t.Errorf("the usage is %q, want %q", got, want)
	}
}

// The limit on storage holds for saves through two processes at the same time, and
// what is refused leaves nothing in S3.
func TestStorageQuotaAcrossProcesses(t *testing.T) {
	objects := s3fake.New(t)
	cfg := configure(t, objects.URL(), nil)
	first, second := launch(t, cfg), launch(t, cfg)
	first.ready(t)
	second.ready(t)
	first.login(t)
	user := newParty(t, first, "ann")
	elsewhere := user.as(user.token, user.workspace)
	elsewhere.url = second.url
	servers := []*server{&user.server, elsewhere}
	first.must(t, "QuotaAdminService/UpdateQuotaLimits", `{"limits":[{"resource":"QUOTA_RESOURCE_STORAGE_BYTES","max":1050}]}`)
	user.must(t, "AgentFileService/CreateAgentFileSpace", `{"space":{"id":"docs","name":"Docs"}}`)

	write := func(s *server, path string, size int) string {
		return s.rpc(t, "AgentFileService/WriteAgentFile", fmt.Sprintf(`{"space_id":"docs","path":%q,"content":%q}`, path, strings.Repeat("x", size)))
	}
	answers := make(chan string)
	for i := range 20 {
		go func() { answers <- write(servers[i%2], fmt.Sprint(i), 100) }()
	}
	got := map[string]int{}
	for range 20 {
		answer := <-answers
		got[answer[:3]]++
		if strings.HasPrefix(answer, "429 ") && (!strings.Contains(answer, "agents.v1.QuotaExceeded") || !strings.Contains(answer, "1000 bytes are in use")) {
			t.Errorf("an answer: %.300s", answer)
		}
	}
	if got["200"] != 10 || got["429"] != 10 {
		t.Errorf("there are the answers %v, want 10 of each", got)
	}
	if keys := objects.Keys("bucket", ""); len(keys) != 10 {
		t.Errorf("there are %d objects in S3, want 10", len(keys))
	}
	storage := elsewhere.must(t, "QuotaService/GetWorkspaceStorage", `{}`)
	if got := at(t, storage, "breakdown", "agent_files"); got != "1000" {
		t.Errorf("the files have %s bytes", got)
	}
	user.must(t, "AgentFileService/DeleteAgentFileSpace", `{"id":"docs"}`)
	user.must(t, "AgentFileService/CreateAgentFileSpace", `{"space":{"id":"docs","name":"Docs"}}`)
	if got := write(elsewhere, "again", 1050); !strings.HasPrefix(got, "200 ") {
		t.Errorf("after the deletion: %.300s", got)
	}
	used := ""
	for _, usage := range elsewhere.must(t, "QuotaService/GetWorkspaceUsage", `{}`)["usage"].([]any) {
		if at(t, usage, "limit", "resource") == "QUOTA_RESOURCE_STORAGE_BYTES" {
			used = at(t, usage, "used")
		}
	}
	if used != "1050" {
		t.Errorf("%q bytes are in use", used)
	}
}
