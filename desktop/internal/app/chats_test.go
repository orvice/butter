//go:build darwin

package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/egoist/mygo/ui"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/prefs"
)

// server has conversations in workspace w1.
type server struct {
	*httptest.Server
	agentsv1connect.UnimplementedSessionServiceHandler
	agentsv1connect.UnimplementedAgentServiceHandler

	mu       sync.Mutex
	threads  []string          // titles, the newest first; the ID is the title
	messages map[string]string // by thread
	ui       map[string]string
	status   int // for everything, when set
	asked    []string
	// gate holds back the messages of a thread until it is closed.
	gate map[string]chan struct{}
}

func serve(t *testing.T) *server {
	t.Helper()
	s := &server{messages: map[string]string{}, ui: map[string]string{}, gate: map[string]chan struct{}{}}
	mux := http.NewServeMux()
	path, h := agentsv1connect.NewSessionServiceHandler(s)
	mux.Handle("/api"+path, http.StripPrefix("/api", h))
	path, h = agentsv1connect.NewAgentServiceHandler(s)
	mux.Handle("/api"+path, http.StripPrefix("/api", h))
	mux.HandleFunc("GET /api/agui/helper/threads/{id}/{what}", s.thread)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		status := s.status
		s.asked = append(s.asked, r.Method+" "+r.URL.Path)
		s.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *server) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

func (s *server) ListAgents(context.Context, *connect.Request[agentsv1.ListAgentsRequest]) (*connect.Response[agentsv1.ListAgentsResponse], error) {
	return connect.NewResponse(&agentsv1.ListAgentsResponse{Agents: []*agentsv1.Agent{{AgentId: "helper", Name: "Helper"}}}), nil
}

func (s *server) ListSessions(_ context.Context, r *connect.Request[agentsv1.ListSessionsRequest]) (*connect.Response[agentsv1.ListSessionsResponse], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	res := &agentsv1.ListSessionsResponse{}
	if r.Header().Get("X-Workspace-ID") == "w1" {
		for i, title := range s.threads {
			state, _ := structpb.NewStruct(map[string]any{"butter:a2ui:binding": fmt.Sprintf(`{"workspace_id":"w1","agent_id":"helper","thread_id":%q}`, title)})
			res.Sessions = append(res.Sessions, &agentsv1.SessionInfo{
				SessionId: "agui-" + title, AppName: "agui", Title: title, State: state,
				LastUpdateTime: timestamppb.New(time.Unix(int64(1e9-i), 0)),
			})
		}
	}
	return connect.NewResponse(res), nil
}

func (s *server) thread(w http.ResponseWriter, r *http.Request) {
	id, what := r.PathValue("id"), r.PathValue("what")
	s.mu.Lock()
	gate := s.gate[id]
	s.mu.Unlock()
	if gate != nil && what == "messages" {
		<-gate
	}
	s.mu.Lock()
	body := s.messages[id]
	if what == "ui" {
		if body = s.ui[id]; body == "" {
			body = `{"surfaces":[]}`
		}
	}
	s.mu.Unlock()
	switch {
	case what == "run":
		w.WriteHeader(http.StatusNoContent)
	case body == "":
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}
}

// said is a history of turns, the user's first.
func said(texts ...string) string {
	out := []map[string]string{}
	for i, text := range texts {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		out = append(out, map[string]string{"id": fmt.Sprint(i), "role": role, "content": text})
	}
	raw, _ := json.Marshal(map[string]any{"messages": out})
	return string(raw)
}

// signIn opens the window in workspace w1 of srv.
func signIn(t *testing.T, srv *server, opts Options, api *fakeAPI) *window {
	t.Helper()
	if opts.Store == nil {
		opts.Store = credentials.NewMemory()
	}
	opts.Prefs = prefs.Data{Server: srv.URL, Username: "lion", WorkspaceID: "w1"}
	if api == nil {
		api = &fakeAPI{workspaces: two}
	}
	w := open(t, opts, api)
	w.typeInto("密码", "secret")
	w.click("登录")
	w.until("搜索对话")
	return w
}

func TestOpenAConversation(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan", "Notes"}
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 40, 20)))
	srv.messages["Plan"] = `{"messages":[
		{"id":"1","role":"user","content":[{"type":"text","text":"# as typed"},{"type":"image","source":{"type":"data","value":"` + base64.StdEncoding.EncodeToString(pic.Bytes()) + `"}},
			{"type":"image","source":{"type":"data","value":"` + base64.StdEncoding.EncodeToString(pic.Bytes()[:40]) + `"}}]},
		{"id":"2","role":"assistant","content":"## Title\n\nsome **bold** text\n\n![chart](https://evil.example/p.png?d=KEY)","toolCalls":[
			{"id":"c1","function":{"name":"search","arguments":"{\"q\":\"butter\"}"}},
			{"id":"c2","function":{"name":"lookup","arguments":"{}"}}]},
		{"id":"3","role":"tool","toolCallId":"c1","content":"{\"hits\":3}"},
		{"id":"4","role":"tool","toolCallId":"c2","content":"{\"error\":\"no network\"}"}],
		"surfaces":[{"surfaceId":"good","messageId":"2"},{"surfaceId":"bad","messageId":"2"},{"surfaceId":"form","messageId":"2"}],
		"interrupts":[{"id":"i","message":"Which env?"}],
		"lastRun":{"status":"failed","error":"model is down","input":"go on"}}`
	srv.ui["Plan"] = `{"surfaces":[
		{"surfaceId":"good","kind":"card","envelopes":[{"version":"v0.9.1","updateComponents":{"components":[
			{"id":"root","component":"Card","child":"c"},{"id":"c","component":"Column","children":["t","k","s","h","a","f","b","d","r"]},
			{"id":"t","component":"Text","variant":"h2","text":"Weather"},{"id":"k","component":"KeyValue","label":"Wind","value":"3 m/s"},
			{"id":"s","component":"Status","tone":"success","text":"Fine"},{"id":"h","component":"HaloProgress","label":"Rain","value":25},
			{"id":"a","component":"AnalyticsChart","title":"Week","data":[{"label":"Mon","value":1.5}]},{"id":"f","component":"FluidAIWorkloads"},
			{"id":"b","component":"CodeBlock","title":"x.go","code":"package x"},{"id":"d","component":"Divider"},
			{"id":"r","component":"Row","justify":"spaceBetween","children":["d2"]},{"id":"d2","component":"Divider","axis":"vertical"}]}}]},
		{"surfaceId":"bad","kind":"card","fallback":"as plain text","envelopes":[{"version":"v0.9.1","updateComponents":{"components":[{"id":"root","component":"Script"}]}}]},
		{"surfaceId":"form","kind":"form","form":{"interruptId":"i","title":"Deploy","question":"Which env?","fields":[{"name":"e","label":"Env","required":true,"options":[{"label":"Prod"},{"label":"Dev"}]}]},"envelopes":[]}]}`

	w := signIn(t, srv, Options{}, nil)
	w.until("Plan", "Notes", "选择左侧的一个对话")
	w.click("Plan")
	w.until("上一次回复失败了")
	w.Resize(1080, 3000) // all rows at once
	w.until("# as typed", "图片无法显示", "Title", "some bold text", "工具 search · 完成", "工具 lookup · 失败",
		"Weather", "3 m/s", "Fine", "25%", "1.5", "package x", "AI 工作负载",
		"这张卡片无法显示", "as plain text", "Which env?", "· Env（必填）：Prod、Dev", "请在网页版里填写",
		"model is down", "当时的消息：go on")
	w.gone("Agent 在等待回答", "这部分内容无法显示", "hits")

	// The address of a picture is shown, and nobody asks for it.
	w.want("https://evil.example/p.png?d=KEY", "外部图片，没有自动加载")
	if len(w.OpenedURLs()) != 0 {
		t.Error("opened an address by itself")
	}
	w.click("在浏览器中打开")
	if got := w.OpenedURLs(); len(got) != 1 || got[0] != "https://evil.example/p.png?d=KEY" {
		t.Errorf("opened %q", got)
	}

	w.click("工具 search · 完成")
	w.Advance(time.Second)
	w.want("参数", "结果", `"q": "butter"`, `"hits": 3`)

	w.click("复制全文")
	if got := w.Clipboard(); !strings.Contains(got, "## 我\n\n# as typed") || !strings.Contains(got, "some **bold** text") || !strings.Contains(got, "［工具：search］") {
		t.Errorf("copied %q", got)
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, r := range srv.asked {
		if !strings.HasPrefix(r, "GET ") && !strings.HasPrefix(r, "POST /api/agents.v1.AgentService/List") && !strings.HasPrefix(r, "POST /api/agents.v1.SessionService/List") {
			t.Errorf("M1 only reads, but sent %s", r)
		}
	}
}

func TestReadingFails(t *testing.T) {
	srv := serve(t)
	srv.status = http.StatusServiceUnavailable
	srv.threads = []string{"Plan"}
	w := signIn(t, srv, Options{}, nil)
	w.until("服务器暂时不可用")
	w.gone("还没有对话")
	srv.set(func() { srv.status = 0 })
	w.click("重新读取列表")
	w.until("Plan")
	w.gone("服务器暂时不可用")

	w.click("Plan") // has no messages: 503
	w.until("服务器暂时不可用")
	w.gone("这个对话没有内容")
	srv.set(func() { srv.messages["Plan"] = said("hello", "hi") })
	w.click("重新读取对话")
	w.until("hello", "hi")

	// A later failure keeps what is there.
	srv.set(func() { srv.status = http.StatusBadGateway })
	w.Key(ui.Cmd, ui.KeyR)
	w.until("服务器暂时不可用")
	w.want("hello")

	srv.set(func() { srv.status = 0; srv.messages["Plan"] = said() })
	w.Key(ui.Cmd, ui.KeyR)
	w.until("这个对话没有内容")
	srv.set(func() { srv.messages["Plan"], srv.ui["Plan"] = said("hello"), "oops" })
	w.Key(ui.Cmd, ui.KeyR)
	w.until("hello", "卡片和表单没能读取")
}

// The answer for a conversation that was left must not show in the next.
func TestALateAnswerIsDropped(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Slow", "Fast"}
	srv.messages["Slow"], srv.messages["Fast"] = said("slow text"), said("fast text")
	slow := make(chan struct{})
	srv.gate["Slow"] = slow
	w := signIn(t, srv, Options{}, nil)
	w.until("Slow")
	w.click("Slow")
	w.Frame()
	w.want("正在读取对话…")
	w.click("Fast")
	w.until("fast text")
	close(slow)
	w.rest()
	w.want("fast text")
	w.gone("slow text")

	w.Key(0, ui.KeyUp)
	w.until("slow text")
	w.gone("fast text")
}

func TestSearch(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan", "Notes"}
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan", "Notes")
	w.typeInto("搜索对话", "PLA")
	w.Frame()
	w.want("Plan")
	w.gone("Notes")
	w.Type("x")
	w.Frame()
	w.want("没有匹配的对话")
}

// An expired session leads back to signing in, and then to where one was.
func TestSessionExpiresWhileTheWindowIsOpen(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	srv.messages["Plan"] = said("hello", "hi")
	store := credentials.NewMemory()
	w := signIn(t, srv, Options{Store: store}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("hello")
	srv.set(func() { srv.status = http.StatusUnauthorized })
	w.Key(ui.Cmd, ui.KeyR)
	w.until("登录已过期，请重新登录", "登录到你的 Butter 服务器")
	w.gone("hello")
	if len(store.Keys()) != 0 {
		t.Error("the refused token is still stored")
	}
	if !w.Focused("密码") {
		t.Error("the password has not the focus")
	}
	w.rest()
	srv.set(func() { srv.status = 0 })
	w.typeInto("密码", "secret")
	w.click("登录")
	w.until("hello", "hi")
	w.gone("登录已过期")
}

func TestAnotherWorkspaceShowsNothingOfTheOneBefore(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	srv.messages["Plan"] = said("hello")
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("hello")
	w.click("切换工作区")
	w.Frame()
	w.click("Team（team）")
	w.until("还没有对话")
	w.gone("Plan", "hello")
	w.click("切换工作区")
	w.Frame()
	w.click("Default（default）")
	w.until("hello") // and back to where one was
}

// While a run is going on, the window waits and then shows its reply.
func TestARunningConversationCatchesUp(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	const run = `"running":{"runId":"r","invocationId":"i"}`
	srv.messages["Plan"] = `{"messages":[{"id":"1","role":"user","content":"hello"}],` + run + `}`
	srv.ui["Plan"] = `{"surfaces":[],` + run + `}`
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("hello", "正在回复，完成后会自动显示。")
	srv.set(func() { srv.messages["Plan"], srv.ui["Plan"] = said("hello", "done now"), "" })
	w.until("done now")
	w.gone("正在回复")
}

func TestLongConversation(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	var long strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&long, "paragraph %d with some text\n\n", i)
	}
	srv.messages["Plan"] = said("hello", long.String())
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("paragraph 1999 with some text") // opens at its end
	if n := len(w.Texts()); n > 300 {
		t.Errorf("%d texts are made for one screen", n)
	}
	w.gone("paragraph 0 with")
}

func TestWhen(t *testing.T) {
	now := time.Date(2027, 1, 2, 15, 0, 0, 0, time.Local)
	for _, tt := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-time.Hour), "14:00"},
		{now.AddDate(0, 0, -1), "1月1日"},
		{now.AddDate(0, 0, -2), "2026-12-31"},
		{time.Unix(0, 0), ""},
	} {
		if got := when(tt.at, now); got != tt.want {
			t.Errorf("%v: %q, want %q", tt.at, got, tt.want)
		}
	}
}
