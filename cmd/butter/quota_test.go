package main

import (
	"fmt"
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
			limit(5)
			if got := try(elsewhere, "one-more"); !strings.HasPrefix(got, "200 ") {
				t.Errorf("after the limit was raised: %s", got)
			}
		})
	}
	usage := elsewhere.rpc(t, "QuotaService/GetWorkspaceUsage", `{}`)
	mine := elsewhere.rpc(t, "QuotaService/GetMyUsage", `{}`)
	if strings.Count(strings.ReplaceAll(usage+mine, " ", ""), `"used":"5"`) != 4 {
		t.Errorf("the usage is %s, %s", usage, mine)
	}
}
