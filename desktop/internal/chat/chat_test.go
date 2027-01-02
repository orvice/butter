package chat

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/desktop/internal/authapi"
)

type fakeAccess struct{ base string }

func (a fakeAccess) Do(r *http.Request) (*http.Response, error) { return http.DefaultClient.Do(r) }
func (a fakeAccess) APIBase() string                            { return a.base }
func (a fakeAccess) UserID() string                             { return "u1" }
func (a fakeAccess) WorkspaceID() string                        { return "ws" }

func serve(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(fakeAccess{srv.URL + "/api"})
}

var thread = Thread{ID: "t/1", AgentID: "a 1"}

// answers serves the two resources of a thread.
func answers(messages, ui string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.EscapedPath() {
		case "/api/agui/a%201/threads/t%2F1/messages":
			_, _ = io.WriteString(w, messages)
		case "/api/agui/a%201/threads/t%2F1/ui":
			_, _ = io.WriteString(w, ui)
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})
}

// --- The list ---------------------------------------------------------------

type fakeSessions struct {
	agentsv1connect.UnimplementedSessionServiceHandler
	pages map[string]*agentsv1.ListSessionsResponse
	asked []*agentsv1.ListSessionsRequest
}

func (f *fakeSessions) ListSessions(_ context.Context, r *connect.Request[agentsv1.ListSessionsRequest]) (*connect.Response[agentsv1.ListSessionsResponse], error) {
	f.asked = append(f.asked, r.Msg)
	return connect.NewResponse(f.pages[r.Msg.GetPageToken()]), nil
}

type fakeAgents struct {
	agentsv1connect.UnimplementedAgentServiceHandler
	err error
}

func (f fakeAgents) ListAgents(_ context.Context, r *connect.Request[agentsv1.ListAgentsRequest]) (*connect.Response[agentsv1.ListAgentsResponse], error) {
	if f.err != nil {
		return nil, f.err
	}
	if r.Msg.GetPageToken() == "" {
		return connect.NewResponse(&agentsv1.ListAgentsResponse{Agents: []*agentsv1.Agent{{AgentId: "a1", Name: "helper", DisplayName: " Helper "}}, NextPageToken: "2"}), nil
	}
	return connect.NewResponse(&agentsv1.ListAgentsResponse{Agents: []*agentsv1.Agent{{AgentId: "a2", Name: "coder", LifecycleStatus: agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED}}}), nil
}

func sessionOf(id, agent, title string, at int64) *agentsv1.SessionInfo {
	raw, _ := json.Marshal(map[string]string{"workspace_id": "ws", "agent_id": agent, "thread_id": id, "principal": "u1"})
	state, _ := structpb.NewStruct(map[string]any{bindingKey: string(raw)})
	return &agentsv1.SessionInfo{SessionId: "agui-" + id, AppName: "agui", Title: title, State: state, LastUpdateTime: timestamppb.New(time.Unix(at, 0))}
}

func TestList(t *testing.T) {
	running := sessionOf("t3", "gone", "", 5)
	running.LatestInvocationStatus = agentsv1.InvocationStatus_INVOCATION_STATUS_RUNNING
	otherWorkspace := sessionOf("t4", "a1", "other workspace", 9)
	otherWorkspace.State.Fields[bindingKey] = structpb.NewStringValue(`{"workspace_id":"ws2","agent_id":"a1","thread_id":"t4"}`)
	otherThread := sessionOf("t5", "a1", "other thread", 9)
	otherThread.SessionId = "agui-t6"
	otherApp := sessionOf("t7", "a1", "other app", 9)
	otherApp.AppName = "telegram"
	broken := sessionOf("t8", "a1", "broken", 9)
	broken.State.Fields[bindingKey] = structpb.NewStringValue(`{`)
	sessions := &fakeSessions{pages: map[string]*agentsv1.ListSessionsResponse{
		"": {NextPageToken: "x", Sessions: []*agentsv1.SessionInfo{
			sessionOf("t1", "a1", " Plan ", 8), sessionOf("t2", "a2", "", 7), otherWorkspace, otherThread, otherApp, broken,
			{SessionId: "agui-t9", AppName: "agui"}, {SessionId: "agui-", AppName: "agui"},
		}},
		"x": {Sessions: []*agentsv1.SessionInfo{sessionOf("t2", "a2", "", 7), running}},
	}}
	mux := http.NewServeMux()
	path, h := agentsv1connect.NewSessionServiceHandler(sessions)
	mux.Handle("/api"+path, http.StripPrefix("/api", h))
	path, h = agentsv1connect.NewAgentServiceHandler(fakeAgents{})
	mux.Handle("/api"+path, http.StripPrefix("/api", h))
	got, err := serve(t, mux).List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := []Agent{{"a1", "Helper"}}; !slices.Equal(got.Agents, want) { // not the deleted one
		t.Errorf("agents %+v", got.Agents)
	}
	var lines []string
	for _, th := range got.Threads {
		lines = append(lines, fmt.Sprintf("%s %s %q %q %v %v", th.ID, th.AgentID, th.AgentName, th.Title, th.AgentGone, th.Running))
	}
	want := `t1 a1 "Helper" "Plan" false false
t2 a2 "coder" "" true false
t3 gone "" "" true true`
	if s := strings.Join(lines, "\n"); s != want {
		t.Errorf("got\n%s\nwant\n%s", s, want)
	}
	for _, r := range sessions.asked {
		if r.GetAppName() != "agui" || r.GetUserId() != "u1" || !r.GetWorkspaceScoped() {
			t.Errorf("asked %v", r)
		}
	}
}

func TestListReportsAFailure(t *testing.T) {
	mux := http.NewServeMux()
	path, h := agentsv1connect.NewAgentServiceHandler(fakeAgents{err: connect.NewError(connect.CodeUnavailable, nil)})
	mux.Handle("/api"+path, http.StripPrefix("/api", h))
	if got, err := serve(t, mux).List(t.Context()); !authapi.Is(err, authapi.KindUnavailable) {
		t.Errorf("got %v, %v", got, err)
	}
}

// --- One conversation -------------------------------------------------------

var png = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 16)...)

const noUI = `{"surfaces":[]}`

func read(t *testing.T, messages, ui string) *Conversation {
	t.Helper()
	c, err := serve(t, answers(messages, ui)).Read(t.Context(), thread)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReadConversation(t *testing.T) {
	c := read(t, `{"threadId":"t/1","messages":[
		{"id":"1","role":"user","content":"hello\nthere"},
		{"id":"2","role":"assistant","content":"**hi**","toolCalls":[
			{"id":"c1","type":"function","function":{"name":"search","arguments":"{\"q\":1}"}},
			{"id":"c2","type":"function","function":{"name":"fail","arguments":"{}"}},
			{"id":"c3","type":"function","function":{"name":"ask_browser","arguments":"{}"}}]},
		{"id":"result:c1","role":"tool","toolCallId":"c1","content":"{\"hits\":3,\"error\":\"\"}"},
		{"id":"result:c2","role":"tool","toolCallId":"c2","content":"{\"error\":\"no network\"}"},
		{"id":"3","role":"user","content":[{"type":"text","text":"look"},
			{"type":"image","source":{"type":"data","value":"`+base64.StdEncoding.EncodeToString(png)+`","mimeType":"text/html"}},
			{"type":"image","source":{"type":"url","value":"https://example.com/a.png"}},
			{"type":"image","source":{"type":"data","value":"PHN2Zz4=","mimeType":"image/png"}},
			{"type":"video"},7]},
		{"id":"4","role":"reasoning","content":"hmm"},
		{"id":"5","role":"assistant","content":{"odd":1}},
		"not a message",
		{"id":"6","role":"assistant"}
	],"interrupts":[{"id":"i1","reason":"x","message":"Which one?"},{"id":"i2","message":"The form"}],
	"surfaces":[{"surfaceId":"s1","messageId":"6"},{"surfaceId":"f1","messageId":"6"}],
	"lastRun":{"status":"cancelled","error":"stopped","input":"look"},"new":{"a":1}}`,
		`{"surfaces":[
			{"surfaceId":"s1","kind":"card","messageId":"live","fallback":"card","envelopes":[{"version":"v0.9.1","updateComponents":{"components":[{"id":"root","component":"Text","text":"x"}]}}]},
			{"surfaceId":"s2","kind":"card","fallback":"loose","envelopes":[]},
			{"surfaceId":"f1","kind":"form","form":{"interruptId":"i2","question":"The form"},"envelopes":[]}]}`)

	if len(c.Messages) != 4 {
		t.Fatalf("%d messages: %+v", len(c.Messages), c.Messages)
	}
	if got := c.Messages[0].Parts; len(got) != 1 || got[0] != Text("hello\nthere") {
		t.Errorf("first turn %+v", got)
	}
	reply := c.Messages[1]
	if reply.Role != RoleAssistant || reply.Parts[0] != Text("**hi**") {
		t.Errorf("reply %+v", reply)
	}
	for i, want := range []ToolCall{
		{ID: "c1", Name: "search", Args: `{"q":1}`, Result: `{"hits":3,"error":""}`, State: ToolDone},
		{ID: "c2", Name: "fail", Args: "{}", Result: `{"error":"no network"}`, State: ToolFailed},
		{ID: "c3", Name: "ask_browser", Args: "{}", State: ToolWaiting},
	} {
		if got := *reply.Parts[i+1].(*ToolCall); got != want {
			t.Errorf("call %d: %+v", i, got)
		}
	}
	pictures := c.Messages[2].Parts
	if len(pictures) != 4 {
		t.Fatalf("parts %+v", pictures)
	}
	if img := pictures[1].(Image); img.MIMEType != "image/png" || len(img.Data) != len(png) {
		t.Errorf("picture %+v", img)
	}
	for _, p := range pictures[2:] {
		if img := p.(Image); img.Data != nil {
			t.Errorf("shows %+v", img)
		}
	}
	if got := c.Messages[3]; got.ID != "6" || len(got.Surfaces) != 2 || got.Surfaces[0].ID != "s1" {
		t.Errorf("cards %+v", got)
	}
	if len(c.Loose) != 1 || c.Loose[0].ID != "s2" {
		t.Errorf("loose %+v", c.Loose)
	}
	if len(c.Questions) != 1 || c.Questions[0].Text != "Which one?" {
		t.Errorf("questions %+v", c.Questions)
	}
	if c.LastRun == nil || !c.LastRun.Stopped || c.LastRun.Input != "look" || c.Empty() {
		t.Errorf("last run %+v", c.LastRun)
	}
}

// The IDs of calls are only unique within a turn with some models.
func TestResultsBelongToTheCallBefore(t *testing.T) {
	turn := func(id, result string) string {
		return fmt.Sprintf(`{"id":%q,"role":"assistant","toolCalls":[{"id":"call-1","function":{"name":"x","arguments":"{}"}}]},{"id":"r","role":"tool","toolCallId":"call-1","content":%q}`, id, result)
	}
	c := read(t, `{"messages":[`+turn("1", "first")+`,`+turn("2", "second")+`]}`, noUI)
	for i, want := range []string{"first", "second"} {
		if got := c.Messages[i].Parts[0].(*ToolCall).Result; got != want {
			t.Errorf("call %d: %q", i, got)
		}
	}
}

// The steps of one run are one message, whose calls can share an ID too.
func TestResultsComeInTheOrderOfTheCalls(t *testing.T) {
	c := read(t, `{"messages":[{"id":"1","role":"assistant","toolCalls":[{"id":"c","function":{"name":"list"}},{"id":"c","function":{"name":"read"}}]},
		{"role":"tool","toolCallId":"c","content":"LIST"},{"role":"tool","toolCallId":"c","content":"READ"},{"role":"tool","toolCallId":"c","content":"more"}]}`, noUI)
	for i, want := range []string{"LIST", "READ"} {
		if got := c.Messages[0].Parts[i].(*ToolCall); got.Result != want || got.State != ToolDone {
			t.Errorf("call %d: %+v", i, got)
		}
	}
}

func TestAnEmptyConversation(t *testing.T) {
	if c := read(t, `{"threadId":"t","messages":[],"interrupts":[],"surfaces":[]}`, noUI); !c.Empty() {
		t.Errorf("got %+v", c)
	}
	if c := read(t, `{"messages":[],"running":{"runId":"r","invocationId":"i"}}`, `{"surfaces":[],"running":{"runId":"r","invocationId":"i"}}`); c.Empty() || c.Running.RunID != "r" {
		t.Errorf("got %+v", c)
	}
}

// A failure is never an empty conversation.
func TestReadFailures(t *testing.T) {
	status := func(code int, contentType, body string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		})
	}
	for name, tt := range map[string]struct {
		h    http.Handler
		want authapi.Kind
	}{
		"expired":      {status(401, "application/json", `{"error":"unauthorized"}`), authapi.KindSessionExpired},
		"no access":    {status(403, "application/json", `{}`), authapi.KindForbidden},
		"agent gone":   {status(404, "application/json", `{}`), authapi.KindNotFound},
		"try later":    {status(503, "application/json", `{}`), authapi.KindUnavailable},
		"server error": {status(500, "text/plain", "x"), authapi.KindServer},
		"a page":       {status(200, "text/html", "<html>"), authapi.KindNotButter},
		"not JSON":     {status(200, "application/json", "<html>"), authapi.KindNotButter},
		"another JSON": {status(200, "application/json", `{"ok":true}`), authapi.KindNotButter},
	} {
		t.Run(name, func(t *testing.T) {
			if c, err := serve(t, tt.h).Read(t.Context(), thread); !authapi.Is(err, tt.want) {
				t.Errorf("got %+v, %v", c, err)
			}
		})
	}
}

// endingAccess ends with the first 401, as account.Access does: what else is
// under way is cut short, with another error.
type endingAccess struct {
	fakeAccess
	ended context.Context
	end   context.CancelFunc
}

var errEnded = errors.New("the access ended")

func (a endingAccess) Do(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultClient.Do(r.WithContext(a.ended))
	if err != nil {
		return nil, errEnded
	}
	if res.StatusCode == http.StatusUnauthorized {
		a.end()
	}
	return res, nil
}

// The refusal of one request cuts the other short, whichever comes first.
func TestReadSaysThatTheSessionExpired(t *testing.T) {
	for _, refused := range []string{"messages", "ui"} {
		t.Run(refused+" first", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/"+refused) {
					<-r.Context().Done()
					return
				}
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer srv.Close()
			ended, end := context.WithCancel(t.Context())
			defer end()
			c := New(endingAccess{fakeAccess{srv.URL + "/api"}, ended, end})
			if got, err := c.Read(t.Context(), thread); !authapi.Is(err, authapi.KindSessionExpired) {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

func TestReadWithoutCards(t *testing.T) {
	c := read(t, `{"messages":[{"id":"1","role":"user","content":"a"}],"surfaces":[{"surfaceId":"s","messageId":"1"}]}`, "oops")
	if c.SurfacesErr == nil || len(c.Messages) != 1 {
		t.Errorf("got %+v", c)
	}
}

// When a run ends between the two requests, both are read again.
func TestReadAgreesOnTheRun(t *testing.T) {
	var asked atomic.Int32
	c := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/ui") {
			_, _ = io.WriteString(w, noUI)
			return
		}
		if asked.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"messages":[],"running":{"runId":"r","invocationId":"i"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"messages":[{"id":"1","role":"user","content":"a"}]}`)
	}))
	got, err := c.Read(t.Context(), thread)
	if err != nil || got.Running != nil || len(got.Messages) != 1 || asked.Load() != 2 {
		t.Errorf("got %+v, %v after %d reads", got, err, asked.Load())
	}
}

// A card that came between the two requests is read as well.
func TestReadAgreesOnTheCards(t *testing.T) {
	var asked atomic.Int32
	c := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case !strings.HasSuffix(r.URL.Path, "/ui"):
			_, _ = io.WriteString(w, `{"messages":[{"id":"1","role":"assistant"}],"surfaces":[{"surfaceId":"s","messageId":"1"}]}`)
		case asked.Add(1) == 1:
			_, _ = io.WriteString(w, noUI)
		default:
			_, _ = io.WriteString(w, `{"surfaces":[{"surfaceId":"s","fallback":"a card"}]}`)
		}
	}))
	got, err := c.Read(t.Context(), thread)
	if err != nil || len(got.Messages) != 1 || len(got.Messages[0].Surfaces) != 1 {
		t.Errorf("got %+v, %v", got, err)
	}
}

// --- A run ------------------------------------------------------------------

func stream(events ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/api/agui/a%201/threads/t%2F1/run" || r.Header.Get("Accept") != "text/event-stream" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			_, _ = fmt.Fprintf(w, ": heartbeat\n\ndata: %s\n\n", e)
		}
	})
}

func TestAttach(t *testing.T) {
	s, err := serve(t, stream(`{"type":"RUN_STARTED","runId":"r"}`, `nonsense`, `{"a":1}`, `{"type":"SOMETHING_NEW"}`, `{"type":"CUSTOM","name":"butter.a2ui"}`, `{"type":"RUN_FINISHED"}`)).Attach(t.Context(), thread)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var got []string
	for {
		ev, err := s.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprint(ev.Type, ev.Name, ev.Ends()))
	}
	if want := "RUN_STARTEDfalse SOMETHING_NEWfalse CUSTOMbutter.a2uifalse RUN_FINISHEDtrue"; strings.Join(got, " ") != want {
		t.Errorf("got %q", got)
	}
}

func TestAttachWithoutARun(t *testing.T) {
	for status, kind := range map[int]authapi.Kind{204: authapi.KindUnknown, 503: authapi.KindUnavailable, 200: authapi.KindNotButter} {
		c := serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		s, err := c.Attach(t.Context(), thread)
		if s != nil || (err == nil) != (status == 204) || authapi.KindOf(err) != kind {
			t.Errorf("%d: %v, %v", status, s, err)
		}
	}
}

// A body that breaks off is the network's fault, also over HTTP/2.
func TestAnAnswerThatBreaksOff(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"messages":[`)
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		}))
		srv.Config.ErrorLog = log.New(io.Discard, "", 0)
		srv.EnableHTTP2 = h2
		srv.StartTLS()
		t.Cleanup(srv.Close)
		_, err := New(tlsAccess{fakeAccess{srv.URL + "/api"}, srv.Client()}).Read(t.Context(), thread)
		if !authapi.Is(err, authapi.KindNetwork) {
			t.Errorf("HTTP/2 %v: %v is of kind %v", h2, err, authapi.KindOf(err))
		}
	}
}

type tlsAccess struct {
	fakeAccess
	http *http.Client
}

func (a tlsAccess) Do(r *http.Request) (*http.Response, error) { return a.http.Do(r) }

// A silent connection is dead; the heartbeats of a quiet run keep it.
func TestAStreamThatFallsSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, w := io.Pipe()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		context.AfterFunc(ctx, func() { _ = r.CloseWithError(ctx.Err()) }) // as the transport does
		s := newStream(&http.Response{Body: r}, cancel)
		defer s.Close()
		go func() {
			for range 10 {
				time.Sleep(streamIdle - time.Second)
				_, _ = io.WriteString(w, ": heartbeat\n\n")
			}
			_, _ = io.WriteString(w, "data: {\"type\":\"X\"}\n\n")
		}()
		if e, err := s.Next(); err != nil || e.Type != "X" {
			t.Errorf("heartbeats did not keep it: %v", err)
		}
		begin := time.Now()
		if _, err := s.Next(); err == nil || time.Since(begin) != streamIdle {
			t.Errorf("ended after %v with %v", time.Since(begin), err)
		}
	})
}
