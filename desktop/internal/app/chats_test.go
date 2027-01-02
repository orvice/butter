//go:build darwin

package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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

	"go.orx.me/apps/butter/desktop/internal/a2ui"
	"go.orx.me/apps/butter/desktop/internal/account"
	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/prefs"
	"go.orx.me/apps/butter/desktop/internal/transcript"
)

// server has conversations in workspace w1.
type server struct {
	*httptest.Server
	agentsv1connect.UnimplementedSessionServiceHandler
	agentsv1connect.UnimplementedAgentServiceHandler

	mu       sync.Mutex
	threads  []string          // titles, the newest first; the ID is the title
	titles   map[string]string // other titles, by ID
	agent    *agentsv1.Agent
	messages map[string]string // by thread
	ui       map[string]string
	status   int // for everything, when set
	asked    []string
	// gate holds back the messages of a thread, or "the list", until it is
	// closed.
	gate map[string]chan struct{}

	// runs answer the turns that are sent, one after the other; posted has
	// their bodies. stop is the status of a Stop.
	runs   []*run
	posted []string
	stop   int
	// turnGate holds the answers back until it is closed.
	turnGate chan struct{}
	open     int
	// agents are there besides agent.
	agents []*agentsv1.Agent
}

func serve(t *testing.T) *server {
	t.Helper()
	s := &server{titles: map[string]string{}, agent: &agentsv1.Agent{AgentId: "helper", Name: "Helper"}, messages: map[string]string{}, ui: map[string]string{}, gate: map[string]chan struct{}{}}
	mux := http.NewServeMux()
	path, h := agentsv1connect.NewSessionServiceHandler(s)
	mux.Handle("/api"+path, http.StripPrefix("/api", h))
	path, h = agentsv1connect.NewAgentServiceHandler(s)
	mux.Handle("/api"+path, http.StripPrefix("/api", h))
	mux.HandleFunc("GET /api/agui/helper/threads/{id}/{what}", s.thread)
	mux.HandleFunc("POST /api/agui/helper", s.post)
	mux.HandleFunc("POST /api/agui/helper/threads/{id}/stop", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		w.WriteHeader(s.stop)
	})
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
	t.Cleanup(func() {
		s.CloseClientConnections()
		s.Close()
	})
	return s
}

// hold holds back what gate says for each of names, until release or the
// end of the test.
func (s *server) hold(t *testing.T, names ...string) (release func()) {
	gate := make(chan struct{})
	release = sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release) // before that of the server, which waits for its requests
	s.set(func() {
		for _, name := range names {
			s.gate[name] = gate
		}
	})
	return release
}

// requests counts those whose path contains part.
func (s *server) requests(part string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.asked {
		if strings.Contains(r, part) {
			n++
		}
	}
	return n
}

func (s *server) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

func (s *server) ListAgents(context.Context, *connect.Request[agentsv1.ListAgentsRequest]) (*connect.Response[agentsv1.ListAgentsResponse], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return connect.NewResponse(&agentsv1.ListAgentsResponse{Agents: append([]*agentsv1.Agent{s.agent}, s.agents...)}), nil
}

func (s *server) ListSessions(_ context.Context, r *connect.Request[agentsv1.ListSessionsRequest]) (*connect.Response[agentsv1.ListSessionsResponse], error) {
	s.mu.Lock()
	gate := s.gate["the list"]
	s.mu.Unlock()
	if gate != nil {
		<-gate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res := &agentsv1.ListSessionsResponse{}
	if r.Header().Get("X-Workspace-ID") == "w1" {
		for i, title := range s.threads {
			state, _ := structpb.NewStruct(map[string]any{"butter:a2ui:binding": fmt.Sprintf(`{"workspace_id":"w1","agent_id":"helper","thread_id":%q}`, title)})
			id := title
			if other, ok := s.titles[id]; ok {
				title = other
			}
			res.Sessions = append(res.Sessions, &agentsv1.SessionInfo{
				SessionId: "agui-" + id, AppName: "agui", Title: title, State: state,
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
	case body == "404":
		w.WriteHeader(http.StatusNotFound)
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
		{"id":"2","role":"assistant","content":"## Title\n\nsome **bold** text\n\n![chart](` + srv.URL + `/leak.png?d=KEY)","toolCalls":[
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
		{"surfaceId":"form","kind":"form","form":{"interruptId":"i","token":"t","revision":1,"title":"Deploy","question":"Which env?","fields":[{"name":"e","label":"Env","type":"single_choice","required":true,"options":[{"value":"p","label":"Prod"},{"value":"d","label":"Dev"}]}]},"envelopes":[{"version":"v0.9.1","updateComponents":{"components":[{"id":"root","component":"Text","text":"x"}]}}]}]}`

	w := signIn(t, srv, Options{}, nil)
	w.until("Plan", "Notes", "选择左侧的一个对话，或开始一个新对话")
	w.click("Plan")
	w.until("上一次回复失败了")
	w.Resize(1080, 3000) // all rows at once
	w.until("# as typed", "图片无法显示", "Title", "some bold text", "工具 search · 完成", "工具 lookup · 失败",
		"Weather", "3 m/s", "Fine", "25%", "1.5", "package x", "AI 工作负载",
		"这张卡片无法显示", "as plain text", "Which env?", "Env（必填）", "Prod", "Dev", "提交",
		"model is down", "当时的消息：go on")
	w.gone("Agent 在等待回答", "这部分内容无法显示", "hits")

	// The address of a picture is shown, and nobody asks for it.
	w.want(srv.URL+"/leak.png?d=KEY", "外部图片，没有自动加载")
	w.rest()
	if len(w.OpenedURLs()) != 0 || srv.requests("leak.png") != 0 {
		t.Error("asked for a picture by itself")
	}
	w.click("在浏览器中打开")
	if got := w.OpenedURLs(); len(got) != 1 || got[0] != srv.URL+"/leak.png?d=KEY" {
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
			t.Errorf("reading sent %s", r)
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

	// A later failure keeps what is there, and is said all the same.
	srv.set(func() { srv.messages["Plan"] = "" })
	w.Key(ui.Cmd, ui.KeyR)
	w.until("重新读取对话")
	w.want("hello")

	srv.set(func() { srv.messages["Plan"] = "404" })
	w.Key(ui.Cmd, ui.KeyR)
	w.until("Agent 已删除或不可用")

	srv.set(func() { srv.messages["Plan"] = said() })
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
	release := srv.hold(t, "Slow")
	w := signIn(t, srv, Options{}, nil)
	w.until("Slow")
	w.click("Slow")
	w.Frame()
	w.want("正在读取对话…")
	w.click("Fast")
	w.until("fast text")
	release()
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

// A reading that was given up says nothing, not even that.
func TestReadingAgainWhileReading(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	srv.messages["Plan"] = said("hello")
	release := srv.hold(t, "Plan")
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.Frame()
	releaseList := srv.hold(t, "the list")
	w.Key(ui.Cmd, ui.KeyR)
	w.Key(ui.Cmd, ui.KeyR)
	w.rest()
	w.want("正在读取对话…")
	w.gone("已取消", "操作失败", "重新读取列表")
	release()
	releaseList()
	w.until("hello")
}

func TestLeavingTheWorkspaceWhileReading(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	srv.messages["Plan"] = said("hello")
	release := srv.hold(t, "Plan")
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.Frame()
	w.click("切换工作区")
	w.Frame()
	w.click("Team（team）")
	release()
	w.until("还没有对话")
	w.rest()
	w.gone("hello", "已取消", "操作失败")
}

// What agents write must not end the app: a panic stays in its row, its
// card, or its conversation.
func TestAPanicStaysWhereItIs(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan", "Other"}
	srv.messages["Plan"], srv.messages["Other"] = said("hello"), said("fine")
	was := layOut
	t.Cleanup(func() { layOut = was })
	layOut = func(_ *transcript.Layout, c *chat.Conversation, _ string) []transcript.Row {
		return append(was(new(transcript.Layout), c, ""),
			transcript.Row{Key: "no surface", Kind: transcript.Surface},
			transcript.Row{Key: "no child", Kind: transcript.Surface, Surface: &a2ui.Surface{Fallback: "its text", Root: &a2ui.Node{Component: "Card", Children: []*a2ui.Node{nil}}}},
			transcript.Row{Key: "last", Kind: transcript.UserText, Text: "after them"})
	}
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("hello", "这部分内容无法显示", "这张卡片无法显示", "its text", "after them")

	w.rest()
	layOut = func(*transcript.Layout, *chat.Conversation, string) []transcript.Row { panic("parser") }
	w.Key(ui.Cmd, ui.KeyR)
	w.until("这个对话的内容无法显示")
	w.rest()
	layOut = was
	w.click("Other")
	w.until("fine")
}

func TestAnIdleWindow(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	api := &fakeAPI{workspaces: two, expires: time.Now().Add(-time.Second)}
	w := signIn(t, srv, Options{}, api)
	w.until("Plan")

	// Coming back soon changes nothing; after a while it refreshes.
	before := srv.requests("ListSessions")
	w.app.returned()
	w.rest()
	if srv.requests("ListSessions") != before {
		t.Error("refreshed at once")
	}
	srv.set(func() { srv.threads = []string{"Plan", "New"} })
	w.app.chats.Peek().refreshed = time.Now().Add(-2 * time.Minute)
	w.app.returned()
	w.until("New")

	// The server still accepts the session, and then it does not.
	w.app.checkExpiry()
	w.rest()
	w.want("Plan")
	api.fail(&authapi.Error{Kind: authapi.KindSessionExpired, Op: "me", Err: errors.New("401")})
	w.app.checkExpiry()
	w.until("登录已过期，请重新登录")

	// Signing out at the same moment says only that.
	w.app.state.Set(account.State{Server: srv.URL})
	w.app.signOut()
	w.app.errText.Set("登录已过期，请重新登录")
	w.until("已退出登录")
	w.gone("登录已过期")
}

// A failure while the window waits for a run does not end the waiting, and
// the list is read again after the run.
func TestWaitingGetsOverAFailure(t *testing.T) {
	srv := serve(t)
	srv.threads, srv.titles["Plan"] = []string{"Plan"}, ""
	const run = `"running":{"runId":"r","invocationId":"i"}`
	srv.messages["Plan"] = `{"messages":[{"id":"1","role":"user","content":"hello"}],` + run + `}`
	srv.ui["Plan"] = `{"surfaces":[],` + run + `}`
	w := signIn(t, srv, Options{}, nil)
	w.until("未命名对话")
	w.click("未命名对话")
	w.until("正在回复，完成后会自动显示。")
	lists := srv.requests("ListSessions")
	srv.set(func() { srv.messages["Plan"] = "" })
	for read := srv.requests("/messages"); srv.requests("/messages") == read; {
		w.rest()
	}
	w.rest()
	w.gone("服务器暂时不可用")
	srv.set(func() { srv.messages["Plan"], srv.ui["Plan"] = said("hello", "done now"), "" })
	w.until("done now")
	w.rest()
	if srv.requests("ListSessions") != lists+1 {
		t.Error("the list was not read again after the run")
	}
	// The server makes the title after the run.
	srv.set(func() { srv.titles["Plan"] = "Greetings" })
	w.Advance(titleDelays[0])
	w.until("Greetings")
	w.gone("未命名对话")
}

func TestAnAgentChangesWhileItsConversationIsOpen(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	srv.messages["Plan"] = said("hello", "hi")
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("hi")
	srv.set(func() {
		srv.agent = &agentsv1.Agent{AgentId: "helper", Name: "Renamed", LifecycleStatus: agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED}
	})
	w.Key(ui.Cmd, ui.KeyR)
	w.until("Renamed（已删除）")
	w.rest()
	w.gone("Helper")
}

func TestOpeningAToolKeepsItInPlace(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	srv.messages["Plan"] = `{"messages":[{"id":"1","role":"user","content":"` + strings.Repeat(`line\n`, 60) + `"},
		{"id":"2","role":"assistant","toolCalls":[{"id":"c","function":{"name":"x","arguments":"{}"}}]},
		{"role":"tool","toolCallId":"c","content":"` + strings.Repeat(`line\n`, 200) + `"}]}`
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("工具 x · 完成")
	before, _ := w.Find("工具 x · 完成")
	w.click("工具 x · 完成")
	w.Advance(time.Second)
	if after, ok := w.Find("工具 x · 完成"); !ok || after.Y != before.Y {
		t.Errorf("it moved from %v to %v", before.Y, after.Y)
	}
}

func TestTheSidebarKeepsItsWidth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	w := signIn(t, serve(t), Options{PrefsPath: path}, nil)
	for i := range 20 {
		w.app.sidebarWidth.Set(float32(300 + i))
		w.Frame()
	}
	if saved, _ := prefs.Load(path); saved.SidebarWidth != 0 {
		t.Error("saved while it is dragged")
	}
	w.Advance(time.Second)
	if saved, _ := prefs.Load(path); saved.SidebarWidth != 319 {
		t.Errorf("saved %v", saved.SidebarWidth)
	}
}

func TestAPictureInsideTheReply(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	srv.messages["Plan"] = said("draw", "![plot](data:image/png;base64,"+strings.Repeat("QUJD", 10000)+")\n\ndone")
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("回复里内嵌的图片，这个版本不显示（image/png;base64，约 40 KB）", "done")
	w.gone("QUJD")
}

func TestPicturesOfEveryFormat(t *testing.T) {
	img := image.NewPaletted(image.Rect(0, 0, 2000, 1000), color.Palette{color.White})
	var asPNG, asJPEG, asGIF bytes.Buffer
	_ = png.Encode(&asPNG, img)
	_ = jpeg.Encode(&asJPEG, img, nil)
	_ = gif.Encode(&asGIF, img, nil)
	asWebP, _ := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	for name, tt := range map[string]struct {
		data   []byte
		height float32
	}{"png": {asPNG.Bytes(), 360}, "jpeg": {asJPEG.Bytes(), 360}, "gif": {asGIF.Bytes(), 360}, "webp": {asWebP, 1}} {
		if h := pictureHeight(tt.data); h != tt.height {
			t.Errorf("%s: %v high", name, h)
		}
		if _, err := decode(tt.data, maxPictureSide); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if h := pictureHeight([]byte("no picture")); h != 0 {
		t.Errorf("no picture is %v high", h)
	}
}

func TestPicturesAreBounded(t *testing.T) {
	ps := pictures{}
	first, _ := ps.get("first")
	for i := range maxPictures - 1 {
		ps.get(fmt.Sprint(i))
	}
	if again, isNew := ps.get("first"); again != first || isNew {
		t.Error("one in use was dropped")
	}
	ps.get("one more")
	if _, ok := ps["0"]; ok || len(ps) != maxPictures || ps["first"] != first {
		t.Errorf("keeps %d pictures, the oldest %v", len(ps), ok)
	}
}
