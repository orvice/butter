package app

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gin-gonic/gin"
	adkrunner "google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/quota"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
)

// inWorkspaceA sends what a client with the root token sends for ws-a.
type inWorkspaceA struct{}

func (inWorkspaceA) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer root-token")
	req.Header.Set("X-Workspace-ID", "ws-a")
	return http.DefaultTransport.RoundTrip(req)
}

// directRuns is the program as its clients see it, with an agent that every
// protocol reaches, and the limits on its runs.
type directRuns struct {
	t     *testing.T
	st    *storage
	model *openaifake.Backend
	url   string
	http  *http.Client
}

func newDirectRuns(t *testing.T) *directRuns {
	t.Helper()
	gin.SetMode(gin.TestMode)
	model := openaifake.New(t)
	model.ScriptRequest("model", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		openaifake.WriteReply(w, req, "hello there")
	})
	cfg := &config.AppConfig{
		APIToken: "root-token",
		Agents: []agentsv1.Agent{{
			WorkspaceId: "ws-a", AgentId: "helper", Name: "Helper", Config: &agentsv1.AgentConfig{Model: "model"},
			EnableAgui: true, EnableOpenaiApi: true, EnableA2A: true,
		}},
		ModelProviders: []agentsv1.ModelProvider{{WorkspaceId: "ws-a", Name: "fake", Type: "openai", BaseUrl: model.URL(), Models: []*agentsv1.ModelConfig{{Name: "model"}}}},
	}
	st := newMemoryStorage("pod", nil)
	if _, err := st.wsRepo.CreateWorkspace(t.Context(), &agentsv1.Workspace{Id: "ws-a", Slug: "ws-a"}); err != nil {
		t.Fatal(err)
	}
	runs, err := runner.NewService(t.Context(), cfg.Agents, cfg.ModelProviders, nil, nil, nil, nil, st.sessions, nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatal(err)
	}
	gate := admission.New(st.quotaRepo, st.invRepo, admission.NewMemory(time.Minute))
	runs.SetInvocationRecorder(st.invRepo)
	runs.SetAdmission(gate)

	routes, handlers := SetupRoutes(cfg, daemon.NewRegistry())
	if _, err := handlers.configStore.CreateAgent(t.Context(), "ws-a", &cfg.Agents[0]); err != nil {
		t.Fatal(err)
	}
	handlers.Wire(&BootstrapResult{
		RunnerSvc: runs, Admission: gate, SessionSvc: st.sessions, InvocationRepo: st.invRepo, WorkspaceRepo: st.wsRepo,
		QuotaRepo: st.quotaRepo, AutomationDefRepo: st.automationDefRepo, SkillRepo: st.skillRepo, AgentOperationRepo: st.agentOpRepo,
		AgentFileRepo: st.fileRepo, SessionImages: st.sessions,
	})
	engine := gin.New()
	routes(engine)
	server := httptest.NewServer(engine)
	t.Cleanup(server.Close)
	return &directRuns{t: t, st: st, model: model, url: server.URL, http: &http.Client{Transport: inWorkspaceA{}}}
}

func (d *directRuns) counted() int64 {
	d.t.Helper()
	n, err := d.st.invRepo.CountStartedSince(d.t.Context(), "ws-a", time.Time{})
	if err != nil {
		d.t.Fatal(err)
	}
	return n["ws-a"]
}

// post sends a JSON body and returns the response with its body.
func (d *directRuns) post(path, body string) (*http.Response, string) {
	d.t.Helper()
	resp, err := d.http.Post(d.url+path, "application/json", strings.NewReader(body))
	if err != nil {
		d.t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		d.t.Fatal(err)
	}
	return resp, string(got)
}

// refusedRPC checks the error of an RPC that a limit of two runs refused.
func refusedRPC(t *testing.T, err error) {
	t.Helper()
	var cerr *connect.Error
	if !errors.As(err, &cerr) || cerr.Code() != connect.CodeResourceExhausted {
		t.Fatalf("err = %v, want resource_exhausted", err)
	}
	if exceeded := quotaDetail(err); exceeded.GetResource() != agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY || exceeded.GetUsed() != 2 || exceeded.GetMax() != 2 {
		t.Errorf("the detail of %v = %v", cerr, exceeded)
	}
}

// quotaDetail returns what an error says about a limit, or nil.
func quotaDetail(err error) *agentsv1.QuotaExceeded {
	cerr, ok := errors.AsType[*connect.Error](err)
	if !ok {
		return nil
	}
	for _, detail := range cerr.Details() {
		if value, err := detail.Value(); err == nil {
			if exceeded, ok := value.(*agentsv1.QuotaExceeded); ok {
				return exceeded
			}
		}
	}
	return nil
}

const reason = "limit reached: at most 2 agent runs in 24 hours per workspace, and 2 are in use"

// Every entry point that is called directly counts its runs and says in its own
// protocol that a limit refused one. A client that sends the same request again,
// with every ID that it can choose, is counted again.
func TestDirectEntryPointsAtTheLimit(t *testing.T) {
	openAI := func(stream string) func(*testing.T, *directRuns, bool) {
		return func(t *testing.T, d *directRuns, refused bool) {
			resp, body := d.post("/api/v1/chat/completions", `{"model":"helper","messages":[{"role":"user","content":"hi"}],"stream":`+stream+`}`)
			if !refused {
				wantType := map[string]string{"true": "text/event-stream", "false": "application/json; charset=utf-8"}[stream]
				if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != wantType || !strings.Contains(body, "hello there") {
					t.Fatalf("status %d, headers %v, body %s", resp.StatusCode, resp.Header, body)
				}
				return
			}
			var refusal struct {
				Error struct{ Message, Type, Code string }
			}
			if err := json.Unmarshal([]byte(body), &refusal); err != nil {
				t.Fatalf("the body is no JSON: %s", body)
			}
			if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("x-should-retry") != "false" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
				t.Errorf("status %d, headers %v", resp.StatusCode, resp.Header)
			}
			if e := refusal.Error; e.Message != reason || e.Type != "insufficient_quota" || e.Code != "insufficient_quota" {
				t.Errorf("error = %+v", e)
			}
		}
	}
	for name, run := range map[string]func(t *testing.T, d *directRuns, refused bool){
		"InvokeAgent": func(t *testing.T, d *directRuns, refused bool) {
			resp, err := agentsv1connect.NewAgentServiceClient(d.http, d.url+"/api").InvokeAgent(t.Context(), connect.NewRequest(&agentsv1.InvokeAgentRequest{
				AgentId: "helper", Input: "hi", AppName: "api", UserId: "ann", SessionId: "s-1",
			}))
			if refused {
				refusedRPC(t, err)
			} else if err != nil || resp.Msg.GetResponse() != "hello there" {
				t.Fatalf("InvokeAgent = %v, %v", resp, err)
			}
		},
		"ReplySession": func(t *testing.T, d *directRuns, refused bool) {
			resp, err := agentsv1connect.NewSessionServiceClient(d.http, d.url+"/api").ReplySession(t.Context(), connect.NewRequest(&agentsv1.ReplySessionRequest{
				AgentId: "helper", Message: "hi", AppName: "api", UserId: "ann", SessionId: "s-1",
			}))
			if refused {
				refusedRPC(t, err)
			} else if err != nil || resp.Msg.GetResponse() != "hello there" {
				t.Fatalf("ReplySession = %v, %v", resp, err)
			}
		},
		"StreamAgent": func(t *testing.T, d *directRuns, refused bool) {
			stream, err := agentsv1connect.NewAgentServiceClient(d.http, d.url+"/api").StreamAgent(t.Context(), connect.NewRequest(&agentsv1.StreamAgentRequest{
				AgentId: "helper", Message: "hi", AppName: "api", UserId: "ann", SessionId: "s-1",
			}))
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			var final string
			for stream.Receive() {
				final += stream.Msg().GetFinal().GetResponse()
			}
			if refused {
				refusedRPC(t, stream.Err())
			} else if stream.Err() != nil || final != "hello there" {
				t.Fatalf("StreamAgent ended with %q, %v", final, stream.Err())
			}
		},
		"AG-UI": func(t *testing.T, d *directRuns, refused bool) {
			_, body := d.post("/api/agui/helper", `{"threadId":"t-1","runId":"r-1","messages":[{"id":"m-1","role":"user","content":"hi"}]}`)
			if refused {
				if !strings.Contains(body, `"code":"quota_exceeded"`) || !strings.Contains(body, reason) {
					t.Errorf("the stream = %s", body)
				}
			} else if !strings.Contains(body, "hello there") {
				t.Fatalf("the stream = %s", body)
			}
		},
		"OpenAI":           openAI("false"),
		"OpenAI streaming": openAI("true"),
		"A2A": func(t *testing.T, d *directRuns, refused bool) {
			_, body := d.post("/a2a/helper", `{"jsonrpc":"2.0","id":7,"method":"tasks/send","params":{"id":"task-1","message":{"role":"user","parts":[{"type":"text","text":"hi"}]}}}`)
			if refused {
				if want := `{"jsonrpc":"2.0","id":7,"error":{"code":-32029,"message":"` + reason + `"}}`; body != want {
					t.Errorf("the answer = %s, want %s", body, want)
				}
			} else if !strings.Contains(body, "hello there") {
				t.Fatalf("the answer = %s", body)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDirectRuns(t)
			if _, err := d.st.quotaRepo.Change(t.Context(), "ws-a", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY: {Max: 2}}, nil); err != nil {
				t.Fatal(err)
			}
			for want := range int64(2) {
				run(t, d, false)
				if got := d.counted(); got != want+1 {
					t.Fatalf("%d runs count, want %d", got, want+1)
				}
			}
			run(t, d, true)
			if got := d.counted(); got != 2 {
				t.Errorf("%d runs count after the refusal, want 2", got)
			}
		})
	}
}

// The handler has to ask the gate itself: the runner does so when the session of
// a new thread is there already.
func TestARefusedChatLeavesNoSession(t *testing.T) {
	d := newDirectRuns(t)
	if _, err := d.st.quotaRepo.Change(t.Context(), "", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS: {Max: 0}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, props := range []string{`{}`, `{"butterRun":{"detach":true}}`} {
		_, body := d.post("/api/agui/helper", `{"threadId":"t-1","runId":"r-1","messages":[{"id":"m-1","role":"user","content":"hi"}],"forwardedProps":`+props+`}`)
		if !strings.Contains(body, `"code":"quota_exceeded"`) {
			t.Errorf("the stream = %s", body)
		}
	}
	all, err := d.st.sessions.List(workspace.WithID(t.Context(), "ws-a"), &session.ListRequest{AppName: "agui"})
	if err != nil || len(all.Sessions) > 0 {
		t.Errorf("there are sessions: %v, %v", all, err)
	}
}

// What is shown goes by the runs of the last 24 hours, as the limit does.
func TestTheRunsOf24Hours(t *testing.T) {
	d := newDirectRuns(t)
	for id, age := range map[string]time.Duration{"old": 25 * time.Hour, "recent": 23 * time.Hour} {
		if err := d.st.invRepo.Save(t.Context(), &agentsv1.Invocation{Id: id, WorkspaceId: "ws-a", StartedAt: timestamppb.New(time.Now().Add(-age))}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := agentsv1connect.NewQuotaServiceClient(d.http, d.url+"/api").GetWorkspaceUsage(t.Context(), connect.NewRequest(&agentsv1.GetWorkspaceUsageRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(got.Msg.GetUsage(), func(u *agentsv1.QuotaUsage) bool {
		return u.GetLimit().GetResource() == agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY
	})
	if i < 0 || got.Msg.GetUsage()[i].GetUsed() != 1 {
		t.Errorf("the usage is %v, want one run", got.Msg)
	}
}

// Several messages for one session all find room. They are stored one after the other,
// so each is checked again when its turn comes.
func TestImagesThatWaitForOneSession(t *testing.T) {
	d := newDirectRuns(t)
	if _, err := d.st.quotaRepo.Change(t.Context(), "", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: 50 << 10}}, nil); err != nil {
		t.Fatal(err)
	}
	waiting := make(chan struct{})
	d.model.ScriptCall("model", func(w http.ResponseWriter, _ *http.Request, req openaifake.ChatCompletionRequest) {
		<-waiting
		openaifake.WriteReply(w, req, "hello there")
	})
	var replies sync.WaitGroup
	var refused atomic.Int32
	for range 6 {
		replies.Go(func() {
			_, err := agentsv1connect.NewSessionServiceClient(d.http, d.url+"/api").ReplySession(t.Context(), connect.NewRequest(&agentsv1.ReplySessionRequest{
				AgentId: "helper", AppName: "api", UserId: "ann", SessionId: "s-1",
				Parts: []*agentsv1.InputPart{{Part: &agentsv1.InputPart_InlineData{InlineData: &agentsv1.InlineData{MimeType: "image/png", Data: make([]byte, 20<<10)}}}},
			}))
			if quotaDetail(err).GetResource() == agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES {
				refused.Add(1)
			} else if err != nil {
				t.Errorf("ReplySession = %v", err)
			}
		})
	}
	time.Sleep(200 * time.Millisecond) // until all of them wait
	close(waiting)
	replies.Wait()
	used, err := d.st.quotaRepo.StorageUsed(t.Context(), "ws-a")
	if err != nil || used["ws-a"] != 40<<10 || refused.Load() != 4 {
		t.Errorf("%v bytes are stored, %v, and %d messages were refused", used, err, refused.Load())
	}
}

// The entry points that take images refuse those that the storage has no room for,
// before anything runs. Text, and images that are not kept in S3, still pass.
func TestImagesWithoutRoom(t *testing.T) {
	d := newDirectRuns(t)
	if _, err := d.st.quotaRepo.Change(t.Context(), "", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: 100}}, nil); err != nil {
		t.Fatal(err)
	}
	large, small := make([]byte, 20<<10), make([]byte, 10<<10)
	input := func(image []byte) []*agentsv1.InputPart {
		return []*agentsv1.InputPart{
			{Part: &agentsv1.InputPart_Text{Text: "hi"}},
			{Part: &agentsv1.InputPart_InlineData{InlineData: &agentsv1.InlineData{MimeType: "image/png", Data: image}}},
		}
	}
	for name, run := range map[string]func(image []byte) error{
		"StreamAgent": func(image []byte) error {
			stream, err := agentsv1connect.NewAgentServiceClient(d.http, d.url+"/api").StreamAgent(t.Context(), connect.NewRequest(&agentsv1.StreamAgentRequest{
				AgentId: "helper", Parts: input(image), AppName: "api", UserId: "ann", SessionId: "s-1",
			}))
			if err != nil {
				return err
			}
			defer stream.Close()
			for stream.Receive() {
			}
			return stream.Err()
		},
		"ReplySession": func(image []byte) error {
			_, err := agentsv1connect.NewSessionServiceClient(d.http, d.url+"/api").ReplySession(t.Context(), connect.NewRequest(&agentsv1.ReplySessionRequest{
				AgentId: "helper", Parts: input(image), AppName: "api", UserId: "ann", SessionId: "s-2",
			}))
			return err
		},
		"AG-UI": func(image []byte) error {
			_, body := d.post("/api/agui/helper", `{"threadId":"t-1","runId":"r-1","messages":[{"id":"m-1","role":"user","content":[{"type":"text","text":"hi"},
				{"type":"image","source":{"type":"data","mimeType":"image/png","value":"`+base64.StdEncoding.EncodeToString(image)+`"}}]}]}`)
			if strings.Contains(body, "hello there") {
				return nil
			}
			if !strings.Contains(body, `"code":"quota_exceeded"`) {
				t.Errorf("the stream = %s", body)
			}
			return &quota.ExceededError{}
		},
	} {
		t.Run(name, func(t *testing.T) {
			before := d.counted()
			err := run(large)
			if name == "AG-UI" {
				if err == nil {
					t.Error("the image was not refused")
				}
			} else if exceeded := quotaDetail(err); exceeded.GetResource() != agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES || exceeded.GetRequested() != int64(len(large)) {
				t.Errorf("err = %v with %v", err, exceeded)
			}
			if got := d.counted(); got != before {
				t.Errorf("%d runs began", got-before)
			}
			if err := run(small); err != nil {
				t.Errorf("a small image: %v", err)
			}
		})
	}
}
