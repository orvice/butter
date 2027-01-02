package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"gopkg.in/yaml.v3"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	"go.orx.me/apps/butter/internal/testsupport/s3fake"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
)

// envH2CAddr makes this test binary run main, listening there for h2c.
const envH2CAddr = "BUTTER_E2E_H2C_ADDR"

func TestMain(m *testing.M) {
	if addr := os.Getenv(envH2CAddr); addr != "" {
		h2cAddr = addr
		main()
		return
	}
	os.Exit(m.Run())
}

type object = map[string]any

// TestEndToEnd runs the real program: two processes that start on an empty
// database at the same time, and a third that has to find everything the first
// wrote.
func TestEndToEnd(t *testing.T) {
	objects := s3fake.New(t)
	model := openaifake.New(t)
	cfg := configure(t, objects.URL(), object{
		"outbound": object{"allow": []string{"127.0.0.1"}},
		"auth": object{
			"initial_admin_username": "admin", "initial_admin_password": "e2e-password",
			"session_ttl": "1h", "native_return_uris": []string{"butter.e2e:/callback"},
			"oauth_providers": object{"github": object{"client_id": "id", "client_secret": "secret", "redirect_url": "http://localhost/callback"}},
		},
	})
	db := openPostgres(t, cfg)

	first, second := launch(t, cfg), launch(t, cfg)
	first.ready(t)
	second.ready(t)
	first.login(t)
	first.fill(t, model)
	signInElsewhere(t, db, second)
	before := first.read(t)
	for name, text := range before {
		if text == "{}" {
			t.Errorf("%s returned nothing", name)
		}
	}
	if len(objects.Keys("bucket", "sessions/")) == 0 {
		t.Error("the image is not in object storage")
	}
	first.stop(t)
	second.stop(t)

	third := launch(t, cfg)
	third.ready(t)
	third.token, third.workspace = first.token, first.workspace // the sign-in outlives the process, too
	after := third.read(t)
	for name, want := range before {
		if after[name] != want {
			t.Errorf("%s after a restart:\n%s\nwant\n%s", name, after[name], want)
		}
	}
	third.continueAndDelete(t, model)
	// The janitor deletes the attachments with its next pass.
	if left := traces(t, db, third.workspace); !slices.Equal(left, []string{"adk_blobs", "workspace_deletions"}) {
		t.Errorf("there is data of the deleted workspace in %v", left)
	}
	for _, key := range objects.Keys("bucket", "") {
		if strings.Contains(key, third.workspace) {
			t.Errorf("%s of the deleted workspace is still in S3", key)
		}
	}
	third.stop(t)
}

// signInElsewhere checks what fill set for signing in at a process that was
// running already.
func signInElsewhere(t *testing.T, db *sql.DB, s *server) {
	t.Helper()
	auth := agentsv1connect.NewAuthServiceClient(http.DefaultClient, s.url)
	if got := call(t, s, auth.BeginOAuthFlow, &agentsv1.BeginOAuthFlowRequest{Provider: "google"}).GetAuthorizeUrl(); !strings.Contains(got, "client_id=google-id&") {
		t.Errorf("the other process signs in through Google at %q", got)
	}
	login := call(t, s, auth.Login, &agentsv1.LoginRequest{Username: "admin", Password: "e2e-password"})
	if left := time.Until(login.GetExpiresAt().AsTime()).Round(time.Minute); left != 2*time.Hour {
		t.Errorf("at the other process a sign-in lasts %v, want the 2 hours the admin set", left)
	}
	var row string
	check(t, db.QueryRowContext(t.Context(), `SELECT login_providers::text FROM login_providers`).Scan(&row))
	if strings.Contains(row, "google-secret") || !strings.Contains(row, "google-id") {
		t.Errorf("the database has %s", row)
	}
}

// openPostgres opens the database that usePostgres made.
func openPostgres(t *testing.T, cfg object) *sql.DB {
	t.Helper()
	uri, err := url.Parse(os.Getenv(pgtest.EnvURI))
	check(t, err)
	uri.Path = "/" + cfg["store"].(object)["db"].(object)["butter"].(object)["db_name"].(string)
	db, err := sql.Open("pgx", uri.String())
	check(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func usePostgres(t *testing.T, cfg object) {
	uri := os.Getenv(pgtest.EnvURI)
	if uri == "" {
		t.Skipf("%s not set", pgtest.EnvURI)
	}
	parsed, err := url.Parse(uri)
	check(t, err)
	port, err := strconv.Atoi(parsed.Port())
	check(t, err)
	password, _ := parsed.User.Password()
	admin, err := sql.Open("pgx", uri)
	check(t, err)
	t.Cleanup(func() { _ = admin.Close() })
	name := "butter_e2e_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = admin.Exec("CREATE DATABASE " + name)
	check(t, err)
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Errorf("drop the test database: %v", err)
		}
	})
	cfg["storage_backend"] = "postgres"
	cfg["store"].(object)["db"] = object{"butter": object{
		"driver": "postgres", "host": parsed.Hostname(), "port": port, "user": parsed.User.Username(), "password": password,
		"db_name": name, "ssl_mode": parsed.Query().Get("sslmode"),
	}}
}

// configure returns the configuration of a program with an administrator, on a
// PostgreSQL database of its own.
func configure(t *testing.T, objects string, more object) object {
	t.Helper()
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		t.Skip("REDIS_ADDR is required for the end-to-end test")
	}
	cfg := object{
		"redis_addr":  redisAddr,
		"store":       object{"s3": object{"main": object{"endpoint": objects, "ak": "a", "sk": "s", "region": "us-east-1", "bucket": "bucket", "use_path_style": true}}},
		"sessions":    object{"s3_bucket": "main", "key_prefix": "sessions"},
		"skills":      object{"s3_bucket": "main", "key_prefix": "skills"},
		"agent_files": object{"s3_bucket": "main", "key_prefix": "files"},
		"auth":        object{"initial_admin_username": "admin", "initial_admin_password": "e2e-password", "session_ttl": "1h"},
	}
	maps.Copy(cfg, more)
	usePostgres(t, cfg)
	return cfg
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// server is one process of the program.
type server struct {
	cmd       *exec.Cmd
	url       string // of the API, once ready
	log       string
	token     string
	workspace string
	exited    chan error
}

// listening is the line in which a server says which port it got. A port chosen
// here beforehand could be taken by the time the server listens on it.
var listening = regexp.MustCompile(`msg="http server listening".* addr=(\S+)`)

func launch(t *testing.T, cfg object) *server {
	t.Helper()
	dir := t.TempDir()
	cfg["server"] = object{"http": object{"addr": "127.0.0.1:0"}, "admin": object{"addr": "127.0.0.1:0"}}
	text, err := yaml.Marshal(cfg)
	check(t, err)
	path := filepath.Join(dir, "butter.yaml")
	check(t, os.WriteFile(path, text, 0o600))
	s := &server{log: filepath.Join(dir, "log"), exited: make(chan error, 1)}
	out, err := os.Create(s.log)
	check(t, err)
	defer out.Close()
	s.cmd = exec.Command(os.Args[0])
	s.cmd.Env = append(os.Environ(), envH2CAddr+"=127.0.0.1:0", "BUTTERFLY_CONFIG_TYPE=file", "BUTTERFLY_CONFIG_FILE_PATH="+path, "BUTTERFLY_TRACING_DISABLE=true")
	s.cmd.Stdout, s.cmd.Stderr = out, out
	check(t, s.cmd.Start())
	go func() { s.exited <- s.cmd.Wait() }()
	t.Cleanup(func() {
		_ = s.cmd.Process.Kill()
		if t.Failed() {
			if text, err := os.ReadFile(s.log); err == nil {
				t.Logf("the end of a server's log:\n%s", text[max(0, len(text)-6000):])
			}
		}
	})
	return s
}

// ready waits until the server answers.
func (s *server) ready(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-s.exited:
			t.Fatalf("the server ended while starting: %v", err)
		case <-time.After(50 * time.Millisecond):
		}
		text, err := os.ReadFile(s.log)
		check(t, err)
		if addr := listening.FindSubmatch(text); addr != nil {
			s.url = "http://" + string(addr[1]) + "/api"
			resp, err := http.Get(strings.TrimSuffix(s.url, "/api") + "/status")
			check(t, err)
			_ = resp.Body.Close()
			return
		}
	}
	t.Fatal("the server did not start")
}

// stop ends the server the way Kubernetes does.
func (s *server) stop(t *testing.T) {
	t.Helper()
	check(t, s.cmd.Process.Signal(syscall.SIGTERM))
	select {
	case err := <-s.exited:
		if err != nil {
			t.Errorf("the server did not end cleanly: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("the server did not end after SIGTERM")
	}
}

func (s *server) authorize(h http.Header) {
	if s.workspace != "" {
		h.Set("X-Workspace-ID", s.workspace)
	}
	if s.token != "" {
		h.Set("Authorization", "Bearer "+s.token)
	}
}

func call[Req, Res any](t *testing.T, s *server, method func(context.Context, *connect.Request[Req]) (*connect.Response[Res], error), msg *Req) *Res {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	req := connect.NewRequest(msg)
	s.authorize(req.Header())
	res, err := method(ctx, req)
	if err != nil {
		t.Fatalf("%T: %v", msg, err)
	}
	return res.Msg
}

func (s *server) login(t *testing.T) {
	auth := agentsv1connect.NewAuthServiceClient(http.DefaultClient, s.url)
	login := call(t, s, auth.Login, &agentsv1.LoginRequest{Username: "admin", Password: "e2e-password"})
	s.token = login.GetToken()
	if left := time.Until(login.GetExpiresAt().AsTime()); left > time.Hour {
		t.Errorf("the session lasts %v, not the hour of auth.session_ttl", left)
	}
	for _, w := range call(t, s, agentsv1connect.NewWorkspaceServiceClient(http.DefaultClient, s.url).ListWorkspaces, &agentsv1.ListWorkspacesRequest{}).GetWorkspaces() {
		if w.GetSlug() == "default" {
			s.workspace = w.GetId()
		}
	}
}

const (
	agentID = "e2e-agent"
	thread  = "e2e-thread"
)

// turn sends one message through AG-UI and returns the stream.
func (s *server) turn(t *testing.T, content any) string {
	t.Helper()
	body, err := json.Marshal(object{
		"threadId": thread, "runId": uuid.NewString(), "tools": []any{}, "context": []any{}, "state": object{}, "forwardedProps": object{},
		"messages": []any{object{"id": uuid.NewString(), "role": "user", "content": content}},
	})
	check(t, err)
	return s.http(t, http.MethodPost, "/api/agui/"+agentID, body)
}

func (s *server) http(t *testing.T, method, path string, body []byte) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(s.url, "/api")+path, bytes.NewReader(body))
	check(t, err)
	req.Header.Set("Content-Type", "application/json")
	s.authorize(req.Header)
	resp, err := http.DefaultClient.Do(req)
	check(t, err)
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	check(t, err)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, text)
	}
	return string(text)
}

func answer(model *openaifake.Backend, text string) {
	model.ScriptRequest("model-a", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		openaifake.WriteReply(w, req, text)
	})
}

// fill writes something of every kind that needs no other service.
func (s *server) fill(t *testing.T, model *openaifake.Backend) {
	c := http.DefaultClient
	call(t, s, agentsv1connect.NewModelProviderServiceClient(c, s.url).CreateModelProvider, &agentsv1.CreateModelProviderRequest{ModelProvider: &agentsv1.ModelProvider{
		Name: "fake", Type: "openai", BaseUrl: model.URL(), ApiKey: "key", Models: []*agentsv1.ModelConfig{{Name: "model-a"}},
	}})
	call(t, s, agentsv1connect.NewSkillServiceClient(c, s.url).CreateSkill, &agentsv1.CreateSkillRequest{
		Name: "e2e-skill", SkillMd: "---\nname: e2e-skill\ndescription: A skill.\n---\nDo it.\n",
	})
	call(t, s, agentsv1connect.NewSkillServiceClient(c, s.url).PutSkillResource, &agentsv1.PutSkillResourceRequest{
		SkillName: "e2e-skill", Path: "references/a.txt", Content: []byte("resource\x00text"),
	})
	files := agentsv1connect.NewAgentFileServiceClient(c, s.url)
	call(t, s, files.CreateAgentFileSpace, &agentsv1.CreateAgentFileSpaceRequest{Space: &agentsv1.AgentFileSpace{Id: "e2e-space", Name: "Space"}})
	call(t, s, files.WriteAgentFile, &agentsv1.WriteAgentFileRequest{SpaceId: "e2e-space", Path: "notes/a.md", Content: "# 笔记"})
	call(t, s, agentsv1connect.NewAgentServiceClient(c, s.url).CreateAgent, &agentsv1.CreateAgentRequest{Agent: &agentsv1.Agent{
		Name: agentID, AgentId: agentID, Type: agentsv1.AgentType_AGENT_TYPE_LLM,
		Config: &agentsv1.AgentConfig{Model: "model-a", Skills: []string{"e2e-skill"}},
	}})
	call(t, s, agentsv1connect.NewBarkDestinationServiceClient(c, s.url).CreateBarkDestination, &agentsv1.CreateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{Key: "phone", Name: "Phone"}, DeviceKey: "device-key",
	})
	call(t, s, agentsv1connect.NewGitHostServiceClient(c, s.url).CreateGitHost, &agentsv1.CreateGitHostRequest{Host: &agentsv1.GitHost{
		Name: "Example", Kind: agentsv1.GitHostKind_GIT_HOST_KIND_GITHUB, ApiBaseUrl: "https://git.example.com/api/v3",
	}})
	clientSecret, twoHours := "google-secret", int32(7200)
	signIn := agentsv1connect.NewAuthAdminServiceClient(c, s.url)
	call(t, s, signIn.UpdateAuthSettings, &agentsv1.UpdateAuthSettingsRequest{Settings: &agentsv1.AuthSettings{SessionTtlSeconds: &twoHours}})
	call(t, s, signIn.PutLoginProvider, &agentsv1.PutLoginProviderRequest{
		Provider:     &agentsv1.LoginProvider{Name: "google", Enabled: true, ClientId: "google-id", RedirectUrl: "https://b.example/callback"},
		ClientSecret: &clientSecret,
	})
	auth := agentsv1connect.NewAuthServiceClient(c, s.url)
	user := call(t, s, auth.CreateUser, &agentsv1.CreateUserRequest{Username: "member", Password: "member-password"}).GetUser()
	workspaces := agentsv1connect.NewWorkspaceServiceClient(c, s.url)
	call(t, s, workspaces.AddWorkspaceMember, &agentsv1.AddWorkspaceMemberRequest{WorkspaceId: s.workspace, Username: user.GetUsername(), Role: "member"})
	call(t, s, workspaces.CreateWorkspace, &agentsv1.CreateWorkspaceRequest{Workspace: &agentsv1.Workspace{Name: "Second", Slug: "second"}})
	if state := call(t, s, auth.BeginOAuthFlow, &agentsv1.BeginOAuthFlowRequest{Provider: "github", Native: &agentsv1.NativeOAuthClient{
		ReturnUri: "butter.e2e:/callback", CodeChallenge: strings.Repeat("a", 43),
	}}).GetState(); state == "" {
		t.Error("BeginOAuthFlow returned no state")
	}
	members := call(t, s, workspaces.ListWorkspaceMembers, &agentsv1.ListWorkspaceMembersRequest{WorkspaceId: s.workspace}).GetMembers()
	if !slices.ContainsFunc(members, func(m *agentsv1.WorkspaceMember) bool { return m.GetUsername() == "member" }) {
		t.Errorf("the members lack their names: %v", members)
	}

	secret := call(t, s, agentsv1connect.NewAPITokenServiceClient(c, s.url).CreateAPIToken, &agentsv1.CreateAPITokenRequest{Name: "ci"}).GetSecret()
	call(t, &server{url: s.url, token: secret, workspace: s.workspace}, agentsv1connect.NewAgentServiceClient(c, s.url).ListAgents, &agentsv1.ListAgentsRequest{})

	// More than the 16 KiB up to which PostgreSQL keeps a message's data itself.
	image := make([]byte, 40<<10)
	_, _ = rand.Read(image)
	copy(image, "\x89PNG\r\n\x1a\n")
	answer(model, "first answer")
	stream := s.turn(t, []any{
		object{"type": "text", "text": "what is this?"},
		object{"type": "image", "source": object{"type": "data", "mimeType": "image/png", "value": base64.StdEncoding.EncodeToString(image)}},
	})
	if !strings.Contains(stream, "first answer") || !strings.Contains(stream, "RUN_FINISHED") {
		t.Fatalf("the turn did not finish:\n%s", stream)
	}

	automations := agentsv1connect.NewAutomationServiceClient(c, s.url)
	call(t, s, automations.CreateAutomation, &agentsv1.CreateAutomationRequest{Automation: &agentsv1.Automation{
		Name: "nightly", Enabled: true, Trigger: &agentsv1.AutomationTrigger{Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL},
		Steps: []*agentsv1.AutomationStep{{
			Name: "ask", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT,
			InvokeAgent: &agentsv1.AutomationInvokeAgentStep{AgentId: agentID, Input: "report"},
		}},
	}})
	run := call(t, s, automations.RunAutomationNow, &agentsv1.RunAutomationNowRequest{Name: "nightly"}).GetRun()
	for deadline := time.Now().Add(15 * time.Second); run.GetFinishedAt() == nil && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		run = call(t, s, automations.GetAutomationRun, &agentsv1.GetAutomationRunRequest{Id: run.GetId()}).GetRun()
	}
	if run.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED {
		t.Fatalf("the automation run is %v", run)
	}
}

// read returns what the program shows of everything fill wrote.
func (s *server) read(t *testing.T) map[string]string {
	t.Helper()
	c := http.DefaultClient
	out := map[string]string{}
	add := func(name string, msg proto.Message) {
		// protojson varies its spacing on purpose.
		text, err := protojson.Marshal(msg)
		check(t, err)
		var compact bytes.Buffer
		check(t, json.Compact(&compact, text))
		out[name] = compact.String()
	}
	add("workspaces", call(t, s, agentsv1connect.NewWorkspaceServiceClient(c, s.url).ListWorkspaces, &agentsv1.ListWorkspacesRequest{}))
	add("members", call(t, s, agentsv1connect.NewWorkspaceServiceClient(c, s.url).ListWorkspaceMembers, &agentsv1.ListWorkspaceMembersRequest{WorkspaceId: s.workspace}))
	add("users", call(t, s, agentsv1connect.NewAuthServiceClient(c, s.url).ListUsers, &agentsv1.ListUsersRequest{}))
	add("sign-in settings", call(t, s, agentsv1connect.NewAuthAdminServiceClient(c, s.url).GetAuthSettings, &agentsv1.GetAuthSettingsRequest{}))
	add("login providers", call(t, s, agentsv1connect.NewAuthAdminServiceClient(c, s.url).ListLoginProviders, &agentsv1.ListLoginProvidersRequest{}))
	add("sign-in page", call(t, s, agentsv1connect.NewAuthServiceClient(c, s.url).ListOAuthProviders, &agentsv1.ListOAuthProvidersRequest{}))
	add("model providers", call(t, s, agentsv1connect.NewModelProviderServiceClient(c, s.url).ListModelProviders, &agentsv1.ListModelProvidersRequest{}))
	add("agents", call(t, s, agentsv1connect.NewAgentServiceClient(c, s.url).ListAgents, &agentsv1.ListAgentsRequest{}))
	add("invocations", call(t, s, agentsv1connect.NewAgentServiceClient(c, s.url).ListAgentInvocations, &agentsv1.ListAgentInvocationsRequest{}))
	add("skill", call(t, s, agentsv1connect.NewSkillServiceClient(c, s.url).GetSkill, &agentsv1.GetSkillRequest{Name: "e2e-skill"}))
	add("skill resource", call(t, s, agentsv1connect.NewSkillServiceClient(c, s.url).GetSkillResource, &agentsv1.GetSkillResourceRequest{SkillName: "e2e-skill", Path: "references/a.txt"}))
	add("agent files", call(t, s, agentsv1connect.NewAgentFileServiceClient(c, s.url).ListAgentFiles, &agentsv1.ListAgentFilesRequest{SpaceId: "e2e-space"}))
	add("agent file", call(t, s, agentsv1connect.NewAgentFileServiceClient(c, s.url).GetAgentFile, &agentsv1.GetAgentFileRequest{SpaceId: "e2e-space", Path: "notes/a.md"}))
	add("bark destinations", call(t, s, agentsv1connect.NewBarkDestinationServiceClient(c, s.url).ListBarkDestinations, &agentsv1.ListBarkDestinationsRequest{}))
	add("git hosts", call(t, s, agentsv1connect.NewGitHostServiceClient(c, s.url).ListGitHosts, &agentsv1.ListGitHostsRequest{}))
	automations := agentsv1connect.NewAutomationServiceClient(c, s.url)
	add("automations", call(t, s, automations.ListAutomations, &agentsv1.ListAutomationsRequest{}))
	runs := call(t, s, automations.ListAutomationRuns, &agentsv1.ListAutomationRunsRequest{AutomationName: "nightly"})
	add("automation runs", runs)
	for _, run := range runs.GetRuns() {
		add("automation steps", call(t, s, automations.ListAutomationStepRuns, &agentsv1.ListAutomationStepRunsRequest{RunId: run.GetId()}))
	}
	sessions := call(t, s, agentsv1connect.NewSessionServiceClient(c, s.url).ListSessions, &agentsv1.ListSessionsRequest{WorkspaceScoped: true})
	add("sessions", sessions)
	for _, info := range sessions.GetSessions() {
		add("session "+info.GetSessionId(), call(t, s, agentsv1connect.NewSessionServiceClient(c, s.url).GetSession, &agentsv1.GetSessionRequest{
			AppName: info.GetAppName(), UserId: info.GetUserId(), SessionId: info.GetSessionId(),
		}))
	}
	out["thread"] = s.http(t, http.MethodGet, "/api/agui/"+agentID+"/threads/"+thread+"/messages", nil)
	if n := strings.Count(out["thread"], "image/png"); n != 1 {
		t.Errorf("the thread has %d images, want 1", n)
	}

	overview := call(t, s, agentsv1connect.NewDashboardServiceClient(c, s.url).GetOverview, &agentsv1.GetOverviewRequest{})
	for name, health := range map[string]*agentsv1.ComponentHealth{"database": overview.GetHealth().GetMongodb(), "redis": overview.GetHealth().GetRedis()} {
		if health.GetStatus() != agentsv1.ComponentHealth_STATUS_HEALTHY {
			t.Errorf("the %s is reported as %v", name, health)
		}
	}
	add("counts", overview.GetCounts())
	var status struct {
		Storage struct {
			ActiveBackend string `json:"active_backend"`
			Persistent    bool   `json:"persistent"`
		} `json:"storage"`
	}
	check(t, json.Unmarshal([]byte(s.http(t, http.MethodGet, "/status", nil)), &status))
	if !status.Storage.Persistent {
		t.Errorf("the storage is reported as %+v", status.Storage)
	}
	return out
}

// continueAndDelete goes on with the conversation, deletes it, and then the
// workspace with everything else.
func (s *server) continueAndDelete(t *testing.T, model *openaifake.Backend) {
	answer(model, "second answer")
	if stream := s.turn(t, "and now?"); !strings.Contains(stream, "second answer") {
		t.Fatalf("the turn after a restart did not finish:\n%s", stream)
	}
	last, ok := model.LastRequest("model-a")
	sent := fmt.Sprint(last.Decoded)
	if !ok || !strings.Contains(sent, "what is this?") || !strings.Contains(sent, "first answer") || !strings.Contains(sent, "image/png;base64") {
		t.Error("the model did not get the conversation from before the restart")
	}
	sessions := agentsv1connect.NewSessionServiceClient(http.DefaultClient, s.url)
	for _, info := range call(t, s, sessions.ListSessions, &agentsv1.ListSessionsRequest{WorkspaceScoped: true}).GetSessions() {
		call(t, s, sessions.DeleteSession, &agentsv1.DeleteSessionRequest{AppName: info.GetAppName(), UserId: info.GetUserId(), SessionId: info.GetSessionId()})
	}
	if left := call(t, s, sessions.ListSessions, &agentsv1.ListSessionsRequest{WorkspaceScoped: true}).GetSessions(); len(left) > 0 {
		t.Errorf("%d sessions are left", len(left))
	}
	call(t, s, agentsv1connect.NewWorkspaceServiceClient(http.DefaultClient, s.url).DeleteWorkspace, &agentsv1.DeleteWorkspaceRequest{Id: s.workspace})
	s = s.as(s.token, "")
	call(t, s, agentsv1connect.NewAuthServiceClient(http.DefaultClient, s.url).Logout, &agentsv1.LogoutRequest{})
}
