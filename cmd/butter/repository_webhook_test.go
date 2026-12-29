package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	"go.orx.me/apps/butter/internal/testsupport/s3fake"
)

// A push reaches the agents through the webhook alone: the reconciler, which
// would find it as well, runs once a day here.
func TestRepositoryWebhook(t *testing.T) {
	var head atomic.Value // the commit the branch is at, also the prompt in it
	var asked atomic.Int64
	head.Store("commit-1")
	git := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		var answer any
		switch path := strings.TrimPrefix(r.URL.Path, "/repos/team/agents/"); {
		case strings.HasPrefix(path, "branches/"):
			answer = object{"commit": object{"sha": head.Load()}}
		case strings.HasPrefix(path, "compare/"):
			answer = object{"status": "ahead"}
		case strings.HasPrefix(path, "git/commits/"):
			answer = object{"tree": object{"sha": "tree"}}
		case strings.HasPrefix(path, "git/trees/"):
			answer = object{"tree": []object{{"path": "agents/the-agent/prompt.md", "mode": "100644", "type": "blob", "size": 8, "sha": "blob"}}}
		case strings.HasPrefix(path, "contents/"):
			_, _ = io.WriteString(w, r.URL.Query().Get("ref"))
			return
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(git.Close)

	cfg := configure(t, s3fake.New(t).URL(), object{
		"outbound": object{"allow": []string{"127.0.0.1"}},
		"git":      object{"encryption_key": "0123456789abcdef0123456789abcdef", "reconcile_interval": "24h", "webhook_base_url": "https://butter.example.com"},
	})
	admin := launch(t, cfg)
	admin.ready(t)
	admin.login(t)
	host := at(t, admin.must(t, "GitHostService/CreateGitHost", `{"host":{"name":"Git","kind":"GIT_HOST_KIND_GITHUB","api_base_url":"`+git.URL+`"}}`), "host", "id")

	model := openaifake.New(t)
	answer(model, "fine")
	bind := func(p *party) (path, secret string) {
		p.must(t, "ModelProviderService/CreateModelProvider", `{"model_provider":{"name":"model","type":"openai","base_url":"`+model.URL()+`","api_key":"k","models":[{"name":"model-a"}]}}`)
		p.must(t, "AgentService/CreateAgent", `{"agent":{"name":"the-agent","agent_id":"the-agent","type":"AGENT_TYPE_LLM","config":{"model":"model-a","instruction":"x"}}}`)
		p.must(t, "WorkspaceRepoBindingService/PutWorkspaceRepoBinding", `{"binding":{"git_host_id":"`+host+`","repository":"team/agents","branch":"main","write_mode":"REPO_BINDING_WRITE_MODE_DIRECT_COMMIT"}}`)
		p.must(t, "WorkspaceRepoBindingService/SetWorkspaceRepoBindingCredential", `{"pat":"pat"}`)
		hook := p.must(t, "WorkspaceRepoBindingService/ConfigureWebhookSecret", `{}`)
		path, ok := strings.CutPrefix(at(t, hook, "callback_url"), "https://butter.example.com")
		if !ok {
			t.Fatalf("the address of the webhook is %s", at(t, hook, "callback_url"))
		}
		return path, at(t, hook, "webhook_secret")
	}
	alice, bob := newParty(t, admin, "alice"), newParty(t, admin, "bob")
	path, secret := bind(alice)
	_, bobs := bind(bob)

	// deliver sends what a Git host does, which has no account here.
	deliver := func(body string, headers map[string]string) int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, strings.TrimSuffix(admin.url, "/api")+path, strings.NewReader(body))
		check(t, err)
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		resp, err := http.DefaultClient.Do(req)
		check(t, err)
		defer resp.Body.Close()
		return resp.StatusCode
	}
	github := func(secret, body string) map[string]string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(body))
		return map[string]string{"X-GitHub-Event": "push", "X-Hub-Signature-256": "sha256=" + hex.EncodeToString(mac.Sum(nil))}
	}
	gitlab := func(secret string) map[string]string {
		return map[string]string{"X-Gitlab-Event": "Push Hook", "X-Gitlab-Token": secret}
	}

	const push = `{"ref":"refs/heads/main"}`
	before := asked.Load()
	for who, headers := range map[string]map[string]string{
		"nobody":                         nil,
		"a GitHub with another secret":   github(bobs, push),
		"a GitLab with another secret":   gitlab(bobs),
		"a GitHub that signed something": github(secret, "{}"),
	} {
		if got := deliver(push, headers); got != http.StatusForbidden {
			t.Errorf("%s got %d", who, got)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if now := asked.Load(); now != before {
		t.Errorf("deliveries that were refused led to %d requests to the Git host", now-before)
	}

	large := `{"ref":"refs/heads/main","commits":"` + strings.Repeat("x", 3<<20) + `"}`
	for i, delivery := range []struct {
		body    string
		headers map[string]string
	}{
		{push, github(secret, push)}, {push, gitlab(secret)}, {large, github(secret, large)}, {large, gitlab(secret)},
	} {
		commit := fmt.Sprintf("commit-%d", i+2)
		head.Store(commit)
		if got := deliver(delivery.body, delivery.headers); got != http.StatusOK {
			t.Fatalf("delivery %d got %d", i, got)
		}
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			alice.must(t, "AgentService/InvokeAgent", `{"agent_id":"the-agent","input":"hi"}`)
			last, _ := model.LastRequest("model-a")
			if strings.Contains(fmt.Sprint(last), commit) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the push of %s does not reach the agent, which works with %.300v: %s", commit, last, alice.rpc(t, "WorkspaceRepoBindingService/GetWorkspaceRepoBinding", `{}`))
			}
		}
	}
	if got := bob.rpc(t, "WorkspaceRepoBindingService/GetWorkspaceRepoBinding", `{}`); strings.Contains(got, "active_commit_sha") {
		t.Errorf("a push for alice changed bob's agents: %s", got)
	}
}
