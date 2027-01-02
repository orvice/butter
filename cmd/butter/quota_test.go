package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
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
			if resource := at(t, usage, "limit", "resource"); create[strings.TrimPrefix(resource, "QUOTA_RESOURCE_")] != "" {
				got = append(got, resource+" "+at(t, usage, "used"))
			}
		}
	}
	want := []string{"QUOTA_RESOURCE_WORKSPACES_PER_USER 8", "QUOTA_RESOURCE_AGENTS 5", "QUOTA_RESOURCE_AUTOMATIONS 6", "QUOTA_RESOURCE_SKILLS 7"}
	if !slices.Equal(got, want) {
		t.Errorf("the usage is %q, want %q", got, want)
	}
}

// Runs count over all processes: those at the same time and those of 24 hours. The
// places of a process that is killed come back by themselves.
func TestRunQuotasAcrossProcesses(t *testing.T) {
	model := openaifake.New(t)
	cfg := configure(t, s3fake.New(t).URL(), object{"outbound": object{"allow": []string{"127.0.0.1"}}})
	first, second := launch(t, cfg), launch(t, cfg)
	first.ready(t)
	second.ready(t)
	first.login(t)
	user := newParty(t, first, "ann")
	user.ids["model"] = model.URL()
	user.must(t, "ModelProviderService/CreateModelProvider", `{"model_provider":{"name":"p","type":"openai","api_key":"k","base_url":"`+model.URL()+`","models":[{"name":"model-a"}]}}`)
	user.must(t, "AgentService/CreateAgent", `{"agent":{"name":"a","agent_id":"a","type":"AGENT_TYPE_LLM","config":{"model":"model-a"}}}`)
	user.must(t, "AutomationService/CreateAutomation", `{"automation":{"name":"report","enabled":true,"trigger":{"type":"AUTOMATION_TRIGGER_TYPE_MANUAL"},"steps":[{"name":"ask","type":"AUTOMATION_STEP_TYPE_INVOKE_AGENT","invoke_agent":{"agent_id":"a","input":"hi"}}]}}`)
	elsewhere := user.as(user.token, user.workspace)
	elsewhere.url = second.url
	second.token = first.token
	second.must(t, "AgentService/ReloadAgents", `{}`) // the other process created the agent

	limit := func(resource string, most int) {
		t.Helper()
		second.must(t, "QuotaAdminService/UpdateQuotaLimits", fmt.Sprintf(`{"limits":[{"resource":"QUOTA_RESOURCE_%s","max":%d}]}`, resource, most))
	}
	invoke := func(s *server) string { return s.rpc(t, "AgentService/InvokeAgent", `{"agent_id":"a","input":"hi"}`) }
	refused := func(got, resource string) {
		t.Helper()
		if !strings.HasPrefix(got, "429 ") || !strings.Contains(got, "agents.v1.QuotaExceeded") || !strings.Contains(got, resource) {
			t.Errorf("one run too many: %s", got)
		}
	}
	usedIn := func(usage any, resource string) string {
		t.Helper()
		for _, usage := range usage.([]any) {
			if u := usage.(map[string]any); at(t, u, "limit", "resource") == "QUOTA_RESOURCE_"+resource {
				return fmt.Sprint(u["used"])
			}
		}
		return "nothing about it"
	}
	used := func(resource string) string {
		t.Helper()
		return usedIn(elsewhere.must(t, "QuotaService/GetWorkspaceUsage", `{}`)["usage"], resource)
	}
	runNow := func() string { return elsewhere.rpc(t, "AutomationService/RunAutomationNow", `{"name":"report"}`) }

	limit("CONCURRENT_RUNS", 1)
	running := make(chan struct{})
	model.ScriptCall("model-a", func(_ http.ResponseWriter, r *http.Request, _ openaifake.ChatCompletionRequest) {
		close(running)
		<-r.Context().Done() // the process that asks is killed
	})
	go func() {
		req, _ := http.NewRequest(http.MethodPost, first.url+"/agents.v1.AgentService/InvokeAgent", strings.NewReader(`{"agent_id":"a","input":"hi"}`))
		req.Header.Set("Content-Type", "application/json")
		user.authorize(req.Header)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	<-running
	refused(invoke(elsewhere), "at the same time")
	if got := used("CONCURRENT_RUNS"); got != "1" {
		t.Errorf("%s runs go on, want 1", got)
	}
	inAll := 0
	for _, ws := range second.must(t, "QuotaAdminService/ListWorkspaceUsage", `{}`)["workspaces"].([]any) {
		if usedIn(ws.(map[string]any)["usage"], "CONCURRENT_RUNS") == "1" {
			inAll++
		}
	}
	if inAll != 1 {
		t.Errorf("in the list of all workspaces a run goes on in %d of them, want 1", inAll)
	}
	// An automation is not refused. It waits for the place.
	run := at(t, elsewhere.must(t, "AutomationService/RunAutomationNow", `{"name":"report"}`), "run", "id")
	report := func() string {
		t.Helper()
		return at(t, elsewhere.must(t, "AutomationService/GetAutomationRun", `{"id":"`+run+`"}`), "run", "status")
	}
	check(t, first.cmd.Process.Kill())
	answer(model, "fine")
	killed := time.Now()
	for got := invoke(elsewhere); !strings.HasPrefix(got, "200 "); got = invoke(elsewhere) {
		if time.Since(killed) > admission.DefaultTTL+10*time.Second {
			t.Fatalf("the place of the killed process is not free: %s", got)
		}
		if got := report(); got == "AUTOMATION_RUN_STATUS_FAILED" {
			t.Fatal("the automation did not wait for the place")
		}
		time.Sleep(time.Second)
	}
	for got := report(); got != "AUTOMATION_RUN_STATUS_SUCCEEDED"; got = report() {
		if got != "AUTOMATION_RUN_STATUS_RUNNING" || time.Since(killed) > admission.DefaultTTL+20*time.Second {
			t.Fatalf("the automation is %s", got)
		}
		time.Sleep(200 * time.Millisecond)
	}

	// With the one that was killed three runs began. What was refused does not count.
	if got := used("RUNS_PER_DAY"); got != "3" {
		t.Errorf("%s runs began, want 3", got)
	}
	limit("RUNS_PER_DAY", 4)
	if got := invoke(elsewhere); !strings.HasPrefix(got, "200 ") {
		t.Errorf("the last run: %s", got)
	}
	for range 2 {
		refused(invoke(elsewhere), "in 24 hours")
		refused(runNow(), "in 24 hours")
	}
	if got := used("RUNS_PER_DAY"); got != "4" {
		t.Errorf("%s runs began, want 4", got)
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
