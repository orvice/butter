package mcpgateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/mcphttp"
	"go.orx.me/apps/butter/internal/netguard"
	_ "go.orx.me/apps/butter/internal/netguard/allowloopback"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	repo "go.orx.me/apps/butter/internal/repo/mcpgateway"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const secret = KeyPrefix + "0123456789"

const (
	success     = agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_SUCCESS
	toolError   = agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_TOOL_ERROR
	failure     = agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE
	deniedCall  = agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_DENIED
	needsInput  = agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_INPUT_REQUIRED
	interrupted = agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_INTERRUPTED
)

// world is a workspace with one key and one server, and what the gateway records.
type world struct {
	mu      sync.Mutex
	key     *agentsv1.MCPGatewayKey
	server  *agentsv1.MCPServer
	calls   []*agentsv1.MCPGatewayCall
	onWrite func() error
}

func (w *world) LookupKey(_ context.Context, secretHash string, _ time.Time) (*agentsv1.MCPGatewayKey, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if secretHash != hash(secret) || w.key.GetRevoked() {
		return nil, repo.ErrNotFound
	}
	return proto.Clone(w.key).(*agentsv1.MCPGatewayKey), nil
}

func (w *world) TouchKey(context.Context, string, time.Time) error { return nil }

func (w *world) GetMCPServer(_ context.Context, workspaceID, id string) (*agentsv1.MCPServer, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if workspaceID != "ws" || id != w.server.GetId() {
		return nil, configrepo.ErrNotFound
	}
	return proto.Clone(w.server).(*agentsv1.MCPServer), nil
}

func (w *world) RecordCall(_ context.Context, call *agentsv1.MCPGatewayCall) error {
	if w.onWrite != nil {
		if err := w.onWrite(); err != nil {
			return err
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, call)
	return nil
}

func (w *world) change(f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f()
}

// recorded waits until there are n records and returns them.
func (w *world) recorded(t *testing.T, n int) []*agentsv1.MCPGatewayCall {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		w.mu.Lock()
		calls := slices.Clone(w.calls)
		w.mu.Unlock()
		if len(calls) >= n || time.Now().After(deadline) {
			if len(calls) != n {
				t.Fatalf("%d records, want %d: %v", len(calls), n, calls)
			}
			return calls
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (w *world) last(t *testing.T, n int) *agentsv1.MCPGatewayCall {
	t.Helper()
	calls := w.recorded(t, n)
	return calls[n-1]
}

// newWorld has a server at url of which the key may use the tools named.
func newWorld(url string, tools ...string) *world {
	return &world{
		key:    &agentsv1.MCPGatewayKey{Id: "key-1", Name: "laptop", WorkspaceId: "ws", Grants: []*agentsv1.MCPGatewayGrant{{ServerId: "srv", Tools: tools}}},
		server: &agentsv1.MCPServer{Id: "srv", WorkspaceId: "ws", Url: url, Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP, Headers: map[string]string{"X-Upstream": "upstream-secret"}},
	}
}

var errReauthorize = errors.New("authorize again")

// serve runs a gateway over the world. Each call is another process.
func (w *world) serve(t *testing.T) (*Gateway, string) {
	t.Helper()
	g := New()
	g.resumeDelay = 10 * time.Millisecond
	g.SetBackend(Backend{
		Keys: w, Servers: w, Calls: w,
		Client: func(_ context.Context, srv *agentsv1.MCPServer) (*http.Client, error) {
			if srv.GetHeaders()["reauthorize"] != "" {
				return nil, fmt.Errorf("token: %w", errReauthorize)
			}
			return mcphttp.Client(srv, mcphttp.WithHeaders(srv.GetHeaders(), netguard.Transport)), nil
		},
		NeedsAuthorization: func(err error) bool { return errors.Is(err, errReauthorize) },
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/gw/{workspace}/{server}", func(rw http.ResponseWriter, r *http.Request) {
		g.Serve(rw, r, r.PathValue("workspace"), r.PathValue("server"))
	})
	server := httptest.NewUnstartedServer(mux)
	server.Config.Protocols = new(http.Protocols)
	server.Config.Protocols.SetHTTP1(true)
	server.Config.Protocols.SetUnencryptedHTTP2(true)
	server.Start()
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
	})
	return g, server.URL + "/gw/ws/srv"
}

type answer struct {
	status int
	header http.Header
	body   string
}

func request(t *testing.T, method, url, body string, headers ...string) answer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Accept", "application/json, text/event-stream")
	for i := 0; i < len(headers); i += 2 {
		if headers[i+1] == "" {
			req.Header.Del(headers[i])
		} else {
			req.Header.Add(headers[i], headers[i+1])
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	return answer{resp.StatusCode, resp.Header, string(text)}
}

func callBody(tool string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":{"q":"hi","password":"hunter2"}}}`
}

const listBody = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

// upstreamServer is a hand-made MCP server that remembers what reached it.
type upstreamServer struct {
	*httptest.Server
	mu   sync.Mutex
	seen []*http.Request
	body []string
}

func newUpstream(t *testing.T, handler http.HandlerFunc) *upstreamServer {
	u := &upstreamServer{}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		u.mu.Lock()
		u.seen, u.body = append(u.seen, r), append(u.body, string(body))
		u.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(u.Close)
	return u
}

func (u *upstreamServer) requests() ([]*http.Request, []string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.seen), slices.Clone(u.body)
}

func respond(contentType, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = io.WriteString(w, body)
	}
}

const okResult = `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"done"}]}}`

// sdkServer is a real MCP server with the tools read, write and 读取.
func sdkServer(opts *mcp.StreamableHTTPOptions) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "1"}, nil)
	type in struct {
		Text string `json:"text"`
	}
	for _, name := range []string{"read", "write"} {
		mcp.AddTool(server, &mcp.Tool{Name: name}, func(_ context.Context, _ *mcp.CallToolRequest, args in) (*mcp.CallToolResult, any, error) {
			if args.Text == "fail" {
				return nil, nil, errors.New("it failed")
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: name + ":" + args.Text}}}, nil, nil
		})
	}
	server.AddResource(&mcp.Resource{URI: "file:///secret", Name: "secret"}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "file:///secret", Text: "secret"}}}, nil
	})
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, opts)
}

type bearer struct{ base http.RoundTripper }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+secret)
	return b.base.RoundTrip(r)
}

// turns sends every request to the next of several processes.
type turns struct {
	urls []string
	next atomic.Int64
}

func (s *turns) RoundTrip(r *http.Request) (*http.Response, error) {
	to, err := r.URL.Parse(s.urls[int(s.next.Add(1))%len(s.urls)])
	if err != nil {
		return nil, err
	}
	r = r.Clone(r.Context())
	r.URL, r.Host = to, to.Host
	return http.DefaultTransport.RoundTrip(r)
}

func TestRealClientsListAndCall(t *testing.T) {
	for _, tt := range []struct {
		name, version string
		opts          *mcp.StreamableHTTPOptions
	}{
		{"stateless protocol", "2026-07-28", &mcp.StreamableHTTPOptions{Stateless: true}},
		{"stateless protocol with JSON", "2026-07-28", &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}},
		{"sessions", "2025-11-25", &mcp.StreamableHTTPOptions{}},
		{"sessions with JSON", "2025-11-25", &mcp.StreamableHTTPOptions{JSONResponse: true}},
		{"sessions with an event store", "2025-11-25", &mcp.StreamableHTTPOptions{EventStore: mcp.NewMemoryEventStore(nil)}},
		{"new client, old server", "2026-07-28", &mcp.StreamableHTTPOptions{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			upstream := newUpstream(t, sdkServer(tt.opts).ServeHTTP)
			w := newWorld(upstream.URL+"/mcp", "read")
			_, one := w.serve(t)
			_, two := w.serve(t)

			// A client that wants to hear about changes would ask for a stream
			// that the gateway does not open.
			client := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "1"}, &mcp.ClientOptions{
				ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {},
			})
			session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
				Endpoint: one, HTTPClient: &http.Client{Transport: bearer{&turns{urls: []string{one, two}}}},
			}, &mcp.ClientSessionOptions{ProtocolVersion: tt.version})
			if err != nil {
				t.Fatal(err)
			}
			tools, err := session.ListTools(t.Context(), nil)
			if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "read" {
				t.Fatalf("tools = %+v, %v, want read only", tools, err)
			}
			// Records are written after the answer and their times are cut to
			// milliseconds: only waiting for each one keeps them in order.
			w.recorded(t, 1)
			result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "read", Arguments: map[string]any{"text": "hi"}})
			if err != nil || result.IsError || result.Content[0].(*mcp.TextContent).Text != "read:hi" {
				t.Fatalf("call = %+v, %v", result, err)
			}
			w.recorded(t, 2)
			if result, err = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "read", Arguments: map[string]any{"text": "fail"}}); err != nil || !result.IsError {
				t.Fatalf("failing call = %+v, %v", result, err)
			}
			w.recorded(t, 3)
			if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "write", Arguments: map[string]any{"text": "hi"}}); err == nil {
				t.Error("a tool that is not granted was called")
			}
			w.recorded(t, 4)
			if _, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "file:///secret"}); err == nil {
				t.Error("a resource was read")
			}
			// The refusals have not ended the session.
			if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "read", Arguments: map[string]any{"text": "again"}}); err != nil {
				t.Errorf("the next call: %v", err)
			}
			if err := session.Close(); err != nil {
				t.Errorf("close: %v", err)
			}
			_, bodies := upstream.requests()
			for _, body := range bodies {
				if strings.Contains(body, `"write"`) || strings.Contains(body, "resources/read") {
					t.Errorf("the server was asked for %s", body)
				}
			}
			got := ""
			for _, call := range w.recorded(t, 5) {
				got += fmt.Sprintf("%s %s %d;", call.GetMethod(), call.GetTool(), call.GetResult())
			}
			if want := "tools/list  1;tools/call read 1;tools/call read 2;tools/call write 4;tools/call read 1;"; got != want {
				t.Errorf("records = %s\nwant      %s", got, want)
			}
		})
	}
}

func TestKeys(t *testing.T) {
	upstream := newUpstream(t, respond("application/json", okResult))
	w := newWorld(upstream.URL, "read")
	_, url := w.serve(t)
	const wrong = KeyPrefix + "wrong"
	for _, tt := range []struct {
		name    string
		url     string
		headers []string
		want    int
	}{
		{"bearer", url, nil, 200},
		{"bearer in lower case", url, []string{"Authorization", "", "Authorization", "bearer " + secret}, 200},
		{"own header", url, []string{"Authorization", "", "X-MCP-Key", secret}, 200},
		{"own header counts", url, []string{"X-MCP-Key", wrong}, 401},
		{"own header counts, rightly", url, []string{"Authorization", "", "Authorization", "Bearer " + wrong, "X-MCP-Key", secret}, 200},
		{"none", url, []string{"Authorization", ""}, 401},
		{"two", url, []string{"Authorization", "", "X-MCP-Key", secret, "X-MCP-Key", secret}, 401},
		{"an API token", url, []string{"Authorization", "", "Authorization", "Bearer bt_123"}, 401},
		{"another workspace", strings.Replace(url, "/ws/", "/other/", 1), nil, 401},
		{"another server", strings.Replace(url, "/srv", "/other", 1), nil, 404},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := request(t, http.MethodPost, tt.url, callBody("read"), tt.headers...)
			if got.status != tt.want || got.header.Get("WWW-Authenticate") != "" {
				t.Errorf("status = %d, want %d: %s", got.status, tt.want, got.body)
			}
		})
	}
	// Refused keys leave no record.
	for _, call := range w.recorded(t, 5) {
		if call.GetResult() != success && call.GetServerId() != "other" {
			t.Errorf("record %v", call)
		}
	}
	w.change(func() { w.key.Revoked = true })
	if got := request(t, http.MethodPost, url, callBody("read")); got.status != 401 {
		t.Errorf("a revoked key: %d", got.status)
	}
}

func TestWhatAKeyMayUse(t *testing.T) {
	list := `{"jsonrpc":"2.0","id":1,"result":{"nextCursor":"n","ttlMs":60000,"cacheScope":"public","tools":[{"name":"read","inputSchema":{"type":"object"}},{"name":"write"},{"name":"read_all"}]}}`
	upstream := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "tools/list") {
			respond("application/json", list)(w, r)
			return
		}
		respond("application/json", okResult)(w, r)
	})
	w := newWorld(upstream.URL)
	_, url := w.serve(t)
	for _, tt := range []struct {
		name   string
		grant  *agentsv1.MCPGatewayGrant
		filter []string
		want   string // the names listed
	}{
		{"nothing", &agentsv1.MCPGatewayGrant{ServerId: "srv"}, nil, ""},
		{"no grant", nil, nil, ""},
		{"one tool", &agentsv1.MCPGatewayGrant{ServerId: "srv", Tools: []string{"read"}}, nil, "read"},
		{"all tools", &agentsv1.MCPGatewayGrant{ServerId: "srv", AllTools: true}, nil, "read write read_all"},
		{"all that the server's filter leaves", &agentsv1.MCPGatewayGrant{ServerId: "srv", AllTools: true}, []string{"write"}, "write"},
		{"none that the filter leaves", &agentsv1.MCPGatewayGrant{ServerId: "srv", Tools: []string{"read"}}, []string{"write"}, "-"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w.change(func() {
				w.key.Grants, w.server.ToolFilter = nil, tt.filter
				if tt.grant != nil {
					w.key.Grants = []*agentsv1.MCPGatewayGrant{tt.grant}
				}
			})
			got := request(t, http.MethodPost, url, listBody)
			if tt.want == "" {
				if got.status != http.StatusNotFound {
					t.Errorf("list = %d %s, want 404", got.status, got.body)
				}
				return
			}
			for _, name := range []string{"read", "write", "read_all"} {
				listed := strings.Contains(got.body, `"name":"`+name+`"`)
				if want := slices.Contains(strings.Fields(tt.want), name); listed != want {
					t.Errorf("%s listed = %v, want %v: %s", name, listed, want, got.body)
				}
				before, _ := upstream.requests()
				called := request(t, http.MethodPost, url, callBody(name))
				after, _ := upstream.requests()
				if allowed := slices.Contains(strings.Fields(tt.want), name); (len(after) > len(before)) != allowed || strings.Contains(called.body, "-32602") == allowed {
					t.Errorf("calling %s: reached the server = %v, want %v: %s", name, len(after) > len(before), allowed, called.body)
				}
			}
			if !strings.Contains(got.body, `"nextCursor":"n"`) || !strings.Contains(got.body, `"ttlMs":0`) || !strings.Contains(got.body, `"cacheScope":"private"`) {
				t.Errorf("list = %s", got.body)
			}
		})
	}
}

func TestWhatNeverReachesTheServer(t *testing.T) {
	upstream := newUpstream(t, respond("application/json", okResult))
	w := newWorld(upstream.URL, "read")
	_, url := w.serve(t)
	for name, body := range map[string]string{
		"another method":              `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"x"}}`,
		"prompts":                     `{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{"name":"read"}}`,
		"a subscription":              `{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen","params":{}}`,
		"a method in another case":    `{"jsonrpc":"2.0","id":1,"method":"Tools/Call","params":{"name":"write"}}`,
		"an unknown notification":     `{"jsonrpc":"2.0","method":"notifications/else"}`,
		"a call without an id":        `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"read"}}`,
		"a notification with an id":   `{"jsonrpc":"2.0","id":1,"method":"notifications/initialized"}`,
		"a batch":                     `[` + callBody("read") + `]`,
		"a batch after spaces":        "\n " + `[` + callBody("read") + `]`,
		"a name twice":                `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write","name":"read"}}`,
		"a name in two cases":         `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read","Name":"write"}}`,
		"a name in the wrong case":    `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"Name":"write"}}`,
		"an escaped name twice":       `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read","n\u0061me":"write"}}`,
		"params twice":                `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read"},"Params":{"name":"write"}}`,
		"params with a long s":        `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read"},"paramſ":{"name":"write"}}`,
		"arguments with a long s":     `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read","arguments":{},"argumentſ":{"a":1}}}`,
		"only a long s":               `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read","argumentſ":{"a":1}}}`,
		"a name with an underscore":   `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read","na_me":"write"}}`,
		"an unknown field":            `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read"},"other":{}}`,
		"the method twice":            `{"jsonrpc":"2.0","id":1,"method":"tools/list","method":"resources/read","params":{}}`,
		"a result with a method":      `{"jsonrpc":"2.0","id":1,"method":"resources/read","result":{},"params":{"uri":"x"}}`,
		"an argument twice":           `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read","arguments":{"a":1,"a":2}}}`,
		"two messages":                listBody + listBody,
		"text after the message":      listBody + `x`,
		"not JSON":                    `hello`,
		"nothing":                     ``,
		"invalid UTF-8":               "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"read\xff\"}}",
		"a name that is no string":    `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":["read"]}}`,
		"params that are no object":   `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":["read"]}`,
		"an id that is null":          `{"jsonrpc":"2.0","id":null,"method":"tools/call","params":{"name":"read"}}`,
		"another version of JSON-RPC": `{"jsonrpc":"1.0","id":1,"method":"tools/list"}`,
		"too much":                    `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read","arguments":{"a":"` + strings.Repeat("x", maxRequest) + `"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			got := request(t, http.MethodPost, url, body)
			if seen, _ := upstream.requests(); len(seen) > 0 {
				t.Fatalf("the server got %s", body)
			}
			if got.status == http.StatusOK && !strings.Contains(got.body, `"error"`) || got.status == 401 || got.status >= 500 {
				t.Errorf("answer = %d %s", got.status, got.body)
			}
		})
	}
}

func TestHeadersMustMatchTheBody(t *testing.T) {
	upstream := newUpstream(t, respond("application/json", okResult))
	w := newWorld(upstream.URL, "read", "读取")
	_, url := w.serve(t)
	version := []string{"Mcp-Protocol-Version", "2026-07-28"}
	for _, tt := range []struct {
		name, tool string
		headers    []string
		ok         bool
	}{
		{"matching", "read", []string{"Mcp-Method", "tools/call", "Mcp-Name", "read"}, true},
		{"encoded", "读取", []string{"Mcp-Method", "tools/call", "Mcp-Name", "=?base64?6K+75Y+W?="}, true},
		{"another tool", "read", []string{"Mcp-Method", "tools/call", "Mcp-Name", "write"}, false},
		{"another tool, encoded", "read", []string{"Mcp-Name", "=?base64?d3JpdGU=?="}, false},
		{"broken encoding", "read", []string{"Mcp-Name", "=?base64?!?="}, false},
		{"another method", "read", []string{"Mcp-Method", "tools/list"}, false},
		{"a header twice", "read", []string{"Mcp-Name", "read", "Mcp-Name", "write"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before, _ := upstream.requests()
			got := request(t, http.MethodPost, url, callBody(tt.tool), append(version, tt.headers...)...)
			after, _ := upstream.requests()
			if reached := len(after) > len(before); reached != tt.ok || !tt.ok && (got.status != 400 || !strings.Contains(got.body, "-32020")) {
				t.Errorf("reached the server = %v, want %v: %d %s", reached, tt.ok, got.status, got.body)
			}
		})
	}
}

func TestErrorsFitTheProtocol(t *testing.T) {
	upstream := newUpstream(t, respond("application/json", okResult))
	w := newWorld(upstream.URL, "read")
	_, url := w.serve(t)
	const other = `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`
	for _, tt := range []struct {
		version, body string
		status        int
		code          string
	}{
		{"2026-07-28", other, 404, "-32601"},
		{"2025-11-25", other, 200, "-32601"}, // a 404 would end the session
		{"", other, 200, "-32601"},
		{"2026-07-28", callBody("write"), 400, "-32602"},
		{"2025-11-25", callBody("write"), 200, "-32602"},
	} {
		got := request(t, http.MethodPost, url, tt.body, "Mcp-Protocol-Version", tt.version)
		if got.status != tt.status || !strings.Contains(got.body, tt.code) || !strings.Contains(got.body, `"id":1`) {
			t.Errorf("version %q: %d %s, want %d with %s", tt.version, got.status, got.body, tt.status, tt.code)
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodOptions} {
		if got := request(t, method, url, ""); got.status != http.StatusMethodNotAllowed || got.header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s = %d %v", method, got.status, got.header)
		}
	}
}

func TestTheServerGetsOnlyWhatIsMeantForIt(t *testing.T) {
	upstream := newUpstream(t, respond("application/json", okResult))
	w := newWorld(upstream.URL+"/mcp?read_only=true", "read")
	_, url := w.serve(t)
	body := ` { "jsonrpc":"2.0", "id":12345678901234567890, "method":"tools/call", "params":{"name":"read","arguments":{"n":12345678901234567890,"id":1,"ID":2}} } `
	got := request(t, http.MethodPost, url+"?read_only=false", body,
		"Cookie", "session=client", "X-Other", "client", "X-Upstream", "client", "Mcp-Session-Id", "s1", "Mcp-Param-Region", "eu")
	if got.status != 200 {
		t.Fatalf("%d %s", got.status, got.body)
	}
	seen, bodies := upstream.requests()
	r := seen[0]
	if r.URL.String() != "/mcp?read_only=true" {
		t.Errorf("address = %s", r.URL)
	}
	for name, want := range map[string]string{"Authorization": "", "Cookie": "", "X-Mcp-Key": "", "X-Other": "", "X-Upstream": "upstream-secret", "Mcp-Session-Id": "s1", "Mcp-Param-Region": "eu"} {
		if r.Header.Get(name) != want {
			t.Errorf("%s = %q, want %q", name, r.Header.Get(name), want)
		}
	}
	if want := `{"jsonrpc":"2.0","id":12345678901234567890,"method":"tools/call","params":{"name":"read","arguments":{"n":12345678901234567890,"id":1,"ID":2}}}`; strings.ReplaceAll(bodies[0], " ", "") != want {
		t.Errorf("body = %s", bodies[0])
	}
	if strings.Contains(fmt.Sprint(r.Header), secret) {
		t.Errorf("the key is in the headers %v", r.Header)
	}
}

func TestSecretsOfTheServerDoNotLeak(t *testing.T) {
	const inPath, inQuery = "path-secret-1234", "query-secret-5678"
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(old)

	address := "/" + inPath + "/mcp?token=" + inQuery
	dead := httptest.NewServer(nil)
	dead.Close()
	for name, handler := range map[string]http.HandlerFunc{
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://other.example"+address, http.StatusTemporaryRedirect)
		},
		"text":  func(w http.ResponseWriter, r *http.Request) { http.Error(w, "Cannot POST "+r.URL.String(), 404) },
		"error": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "at "+r.URL.String(), 500) },
		"JSON-RPC error": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32600,"message":"no","data":{"at":"%s"}}}`, strings.ReplaceAll(r.URL.Path, "/", `\/`))
		},
		"login": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://x`+r.URL.String()+`"`)
			w.Header().Set("Set-Cookie", "a="+inPath)
			w.WriteHeader(401)
		},
		"page":        respond("text/html", "<a href=\""+address+"\">"),
		"not JSON":    respond("application/json", address),
		"unreachable": nil,
	} {
		t.Run(name, func(t *testing.T) {
			base := dead.URL
			if handler != nil {
				base = newUpstream(t, handler).URL
			}
			w := newWorld(base+address, "read")
			_, url := w.serve(t)
			for _, body := range []string{callBody("read"), listBody} {
				got := request(t, http.MethodPost, url, body)
				all := fmt.Sprint(got.status, got.header, got.body)
				if name == "not JSON" && body != listBody {
					continue // what a tool says is the server's own affair
				}
				if strings.Contains(all, inPath) || strings.Contains(all, inQuery) || got.header.Get("Location") != "" {
					t.Errorf("answer = %s", all)
				}
				if got.status == 401 || got.status == 403 {
					t.Errorf("status = %d, which makes clients sign in", got.status)
				}
			}
			got := request(t, http.MethodDelete, url, "", "Mcp-Session-Id", "x")
			if all := fmt.Sprint(got.header, got.body); strings.Contains(all, inPath) || got.status == 401 {
				t.Errorf("DELETE = %d %s", got.status, all)
			}
			for _, call := range w.recorded(t, 2) {
				if strings.Contains(call.String(), inPath) || strings.Contains(call.String(), inQuery) {
					t.Errorf("record = %v", call)
				}
			}
		})
	}
	if text := logged.String(); strings.Contains(text, inPath) || strings.Contains(text, inQuery) || strings.Contains(text, secret) {
		t.Errorf("log = %s", text)
	}
}

func TestResults(t *testing.T) {
	sse := func(messages ...string) http.HandlerFunc {
		return respond("text/event-stream", "event: message\ndata: "+strings.Join(messages, "\n\nevent: message\ndata: ")+"\n\n")
	}
	const progress = `{"jsonrpc":"2.0","method":"notifications/progress","params":{"progress":1}}`
	for _, tt := range []struct {
		name    string
		handler http.HandlerFunc
		result  agentsv1.MCPGatewayCallResult
		code    string
	}{
		{"success", respond("application/json", okResult), success, ""},
		{"success in a stream", sse(progress, okResult), success, ""},
		{"tool error", respond("application/json", `{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[{"type":"text","text":"upstream words"}]}}`), toolError, "tool_error"},
		{"protocol error in a stream", sse(progress, `{"jsonrpc":"2.0","id":1,"error":{"code":-1,"message":"upstream words"}}`), toolError, "tool_error"},
		{"protocol error with a status", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32022,"message":"upstream words","data":{"supported":["2025-11-25"]}}}`)
		}, toolError, "http_400"},
		{"needs input", sse(`{"jsonrpc":"2.0","id":1,"result":{"resultType":"input_required","requestState":"upstream words"}}`), needsInput, ""},
		{"session over", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "upstream words", 404) }, failure, "http_404"},
		{"busy", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "upstream words", 429) }, failure, "http_429"},
		{"credentials refused", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }, failure, "needs_authorization"},
		{"no answer", sse(progress), failure, "no_response"},
		{"empty stream", respond("text/event-stream", ""), failure, "no_response"},
		{"empty JSON", respond("application/json", ""), failure, "no_response"},
		{"half a JSON", respond("application/json", `{"jsonrpc":"2.0","id":1,"result":{`), failure, "no_response"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(newUpstream(t, tt.handler).URL, "read")
			_, url := w.serve(t)
			got := request(t, http.MethodPost, url, callBody("read"))
			call := w.last(t, 1)
			if call.GetResult() != tt.result || call.GetErrorCode() != tt.code {
				t.Errorf("record = %v %q, want %v %q; answer %d %s", call.GetResult(), call.GetErrorCode(), tt.result, tt.code, got.status, got.body)
			}
			if call.GetKeyId() != "key-1" || call.GetKeyName() != "laptop" || call.GetServerId() != "srv" || call.GetTool() != "read" || call.GetWorkspaceId() != "ws" {
				t.Errorf("record = %v", call)
			}
			if call.GetArguments() != `{"q":"hi","password":"[REDACTED]"}` || call.GetArgumentsSize() != int64(len(`{"q":"hi","password":"hunter2"}`)) || strings.Contains(call.String(), "upstream words") {
				t.Errorf("record = %v", call)
			}
			if kept := call.GetExpiresAt().AsTime().Sub(call.GetStartedAt().AsTime()); kept < 29*24*time.Hour || kept > 31*24*time.Hour {
				t.Errorf("kept for %v, want 30 days", kept)
			}
			// However it ended, the client is told.
			if tt.code == "no_response" && tt.name != "half a JSON" && !strings.Contains(got.body, `"error"`) {
				t.Errorf("answer = %d %s", got.status, got.body)
			}
		})
	}
}

func TestACallThatNeedsAuthorization(t *testing.T) {
	w := newWorld("http://127.0.0.1:1", "read")
	w.server.Headers["reauthorize"] = "yes"
	_, url := w.serve(t)
	got := request(t, http.MethodPost, url, callBody("read"))
	if got.status != 200 || !strings.Contains(got.body, "dashboard") || w.last(t, 1).GetErrorCode() != "needs_authorization" {
		t.Errorf("%d %s", got.status, got.body)
	}
}

func TestABrokenStreamIsResumed(t *testing.T) {
	var asked []string
	upstream := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Mcp-Session-Id", "s1")
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, "id: 1\nretry: 5\ndata:\n\n")
			return
		}
		asked = append(asked, r.Header.Get("Last-Event-ID")+" "+r.Header.Get("Mcp-Session-Id")+" "+r.Header.Get("X-Upstream"))
		if len(asked) == 1 {
			_, _ = io.WriteString(w, "id: 2\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\nid: 3\ndata: {\"cut")
			return
		}
		_, _ = io.WriteString(w, "id: 3\r\ndata: "+okResult+"\r\n\r\n")
	})
	w := newWorld(upstream.URL, "read")
	_, url := w.serve(t)

	got := request(t, http.MethodPost, url, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	if want := []string{"1 s1 upstream-secret", "2 s1 upstream-secret"}; !slices.Equal(asked, want) {
		t.Errorf("asked for the rest with %q, want %q", asked, want)
	}
	if !strings.Contains(got.body, `"done"`) || strings.Contains(got.body, "cut") || strings.Contains(got.body, "id: ") || strings.Contains(got.body, "retry") {
		t.Errorf("answer = %s", got.body)
	}

	// The new protocol has nothing to resume.
	asked = nil
	got = request(t, http.MethodPost, url, callBody("read"), "Mcp-Protocol-Version", "2026-07-28")
	if len(asked) > 0 || !strings.Contains(got.body, `"error"`) {
		t.Errorf("asked %q, answer = %s", asked, got.body)
	}
}

func TestACallIsInterrupted(t *testing.T) {
	arrived, gone := make(chan struct{}, 2), make(chan struct{}, 2)
	upstream := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_ = http.NewResponseController(w).Flush()
		arrived <- struct{}{}
		<-r.Context().Done()
		gone <- struct{}{}
	})
	w := newWorld(upstream.URL, "read")
	g, url := w.serve(t)

	t.Run("by the client", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(callBody("read")))
		req.Header.Set("X-MCP-Key", secret)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		<-arrived
		cancel()
		<-gone
		resp.Body.Close()
		if call := w.last(t, 1); call.GetResult() != interrupted {
			t.Errorf("record = %v", call)
		}
	})
	t.Run("by a shutdown", func(t *testing.T) {
		answers := make(chan answer, 1)
		go func() { answers <- request(t, http.MethodPost, url, callBody("read")) }()
		<-arrived
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if err := g.Shutdown(ctx); err != nil {
			t.Error(err)
		}
		// The record is there as soon as Shutdown returns.
		w.mu.Lock()
		n := len(w.calls)
		w.mu.Unlock()
		if n != 2 || w.last(t, 2).GetResult() != interrupted {
			t.Errorf("%d records", n)
		}
		if got := <-answers; !strings.Contains(got.body, "restarting") {
			t.Errorf("answer = %s", got.body)
		}
		if got := request(t, http.MethodPost, url, callBody("read")); got.status != http.StatusServiceUnavailable {
			t.Errorf("a request after the shutdown = %d", got.status)
		}
	})
}

func TestShutdownWaitsForCallsAndRecords(t *testing.T) {
	arrived, goOn := make(chan struct{}), make(chan struct{})
	upstream := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		close(arrived)
		<-goOn
		respond("application/json", okResult)(w, r)
	})
	w := newWorld(upstream.URL, "read")
	w.onWrite = func() error { time.Sleep(100 * time.Millisecond); return nil }
	g, url := w.serve(t)
	answers := make(chan answer, 1)
	go func() { answers <- request(t, http.MethodPost, url, callBody("read")) }()
	<-arrived
	time.AfterFunc(50*time.Millisecond, func() { close(goOn) })
	if err := g.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	n := len(w.calls)
	w.mu.Unlock()
	if got := <-answers; got.body != okResult || n != 1 {
		t.Errorf("answer = %s, %d records", got.body, n)
	}
}

func TestRecordsDoNotHoldUpTheClient(t *testing.T) {
	upstream := newUpstream(t, respond("application/json", okResult))
	w := newWorld(upstream.URL, "read")
	release := make(chan struct{})
	w.onWrite = func() error { <-release; return errors.New("the database is gone") }
	_, url := w.serve(t)
	began := time.Now()
	got := request(t, http.MethodPost, url, callBody("read"))
	if got.body != okResult || time.Since(began) > 2*time.Second {
		t.Errorf("answer after %v: %s", time.Since(began), got.body)
	}
	close(release)
}

func TestTheGatewayDoesNotCallItself(t *testing.T) {
	w := newWorld("", "read")
	_, url := w.serve(t)
	w.server.Url = url
	w.server.Headers = map[string]string{"X-MCP-Key": secret, loopHeader: ""}
	if got := request(t, http.MethodPost, url, callBody("read")); !strings.Contains(got.body, "508") {
		t.Errorf("answer = %d %s", got.status, got.body)
	}
	if call := w.last(t, 1); call.GetErrorCode() != "http_508" {
		t.Errorf("record = %v", call)
	}
}

func TestTimes(t *testing.T) {
	silent := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}
	t.Run("silence ends", func(t *testing.T) {
		w := newWorld(newUpstream(t, silent).URL, "read")
		g, url := w.serve(t)
		g.idle, g.heartbeat = 150*time.Millisecond, 20*time.Millisecond
		got := request(t, http.MethodPost, url, callBody("read"))
		if !strings.Contains(got.body, ":\n") || !strings.Contains(got.body, "in time") || w.last(t, 1).GetErrorCode() != "timeout" {
			t.Errorf("answer = %s", got.body)
		}
	})
	t.Run("before the headers too", func(t *testing.T) {
		w := newWorld(newUpstream(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }).URL, "read")
		g, url := w.serve(t)
		g.idle, g.heartbeat = 100*time.Millisecond, 10*time.Millisecond
		got := request(t, http.MethodPost, url, callBody("read"))
		if strings.Contains(got.body, ":\n") || !strings.Contains(got.body, "in time") {
			t.Errorf("answer = %s", got.body)
		}
	})
	t.Run("the server's own limit", func(t *testing.T) {
		w := newWorld(newUpstream(t, silent).URL, "read")
		w.server.TimeoutSeconds = 1
		_, url := w.serve(t)
		if got := request(t, http.MethodPost, url, callBody("read")); !strings.Contains(got.body, "in time") || w.last(t, 1).GetErrorCode() != "timeout" {
			t.Errorf("answer = %s", got.body)
		}
	})
}

func TestTooMuchToFilter(t *testing.T) {
	big := `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"read","description":"` + strings.Repeat("x", maxParsed) + `"}]}}`
	for _, handler := range []http.HandlerFunc{respond("application/json", big), respond("text/event-stream", "data: "+big+"\n\n")} {
		w := newWorld(newUpstream(t, handler).URL, "read")
		_, url := w.serve(t)
		if got := request(t, http.MethodPost, url, listBody); !strings.Contains(got.body, "too large") || w.last(t, 1).GetErrorCode() != "too_large" {
			t.Errorf("answer of %d bytes", len(got.body))
		}
	}
	// What a tool returns passes through, however much it is.
	large := strings.Replace(okResult, "done", strings.Repeat("x", 2*maxParsed), 1)
	w := newWorld(newUpstream(t, respond("text/event-stream", "data: "+large+"\n\n")).URL, "read")
	_, url := w.serve(t)
	if got := request(t, http.MethodPost, url, callBody("read")); got.body != "data: "+large+"\n\n" || w.last(t, 1).GetResult() != success {
		t.Errorf("answer of %d bytes, want %d", len(got.body), len(large))
	}
}

func TestRetention(t *testing.T) {
	w := newWorld(newUpstream(t, respond("application/json", okResult)).URL, "read")
	_, url := w.serve(t)
	for i, tt := range []struct {
		days *int32
		want int
	}{{nil, 30}, {proto.Int32(0), 30}, {proto.Int32(7), 7}, {proto.Int32(365), 365}} {
		w.change(func() { w.server.GatewayLogRetentionDays = tt.days })
		request(t, http.MethodPost, url, callBody("read"))
		call := w.last(t, i+1)
		if got := call.GetStartedAt().AsTime().AddDate(0, 0, tt.want).Sub(call.GetExpiresAt().AsTime()).Abs(); got > time.Second {
			t.Errorf("%v days: off by %v", tt.days, got)
		}
	}
}

// Who runs a server decides what it answers, so an answer must not cost the other
// workspaces their CPU time.
func TestHostileAnswersCostLittle(t *testing.T) {
	var fields, tools strings.Builder
	names := make([]string, 100_000)
	for i := range names {
		names[i] = fmt.Sprintf("t%d", i)
		fmt.Fprintf(&fields, `"f%d":1,`, i)
		fmt.Fprintf(&tools, `,{"name":"t%d"}`, i)
	}
	for name, body := range map[string]string{
		"many fields": `{"jsonrpc":"2.0","id":1,"result":{` + fields.String() + `"tools":[]}}`,
		"many tools":  `{"jsonrpc":"2.0","id":1,"result":{"tools":[` + tools.String()[1:] + `]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(newUpstream(t, respond("application/json", body)).URL, names...)
			w.server.ToolFilter = names
			_, url := w.serve(t)
			began := time.Now()
			if got := request(t, http.MethodPost, url, listBody); got.status != 200 || strings.Contains(got.body, `"error"`) {
				t.Fatalf("%d %.200s", got.status, got.body)
			}
			if took := time.Since(began); took > 30*time.Second { // it took minutes
				t.Errorf("it took %v", took)
			}
		})
	}
}

func TestLargeArguments(t *testing.T) {
	w := newWorld(newUpstream(t, respond("application/json", okResult)).URL, "read")
	_, url := w.serve(t)
	body := strings.Replace(callBody("read"), `"hi"`, `"`+strings.Repeat("token=x ", 450_000)+`"`, 1)
	request(t, http.MethodPost, url, body)
	call := w.last(t, 1)
	if !call.GetArgumentsTruncated() || call.GetArgumentsSize() < 3<<20 || len(call.GetArguments()) > maxArguments {
		t.Errorf("%d of %d bytes kept", len(call.GetArguments()), call.GetArgumentsSize())
	}
}

func TestTheServersLimitReplacesTheIdleLimit(t *testing.T) {
	w := newWorld(newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		respond("application/json", okResult)(w, r)
	}).URL, "read")
	w.server.TimeoutSeconds = 5
	g, url := w.serve(t)
	g.idle = 50 * time.Millisecond
	if got := request(t, http.MethodPost, url, callBody("read")); got.body != okResult {
		t.Errorf("answer = %s", got.body)
	}
}

func TestAResponseThatIsNotDelivered(t *testing.T) {
	status := http.StatusServiceUnavailable
	w := newWorld(newUpstream(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }).URL, "read")
	_, url := w.serve(t)
	const response = `{"jsonrpc":"2.0","id":7,"result":{"roots":[]}}`
	if got := request(t, http.MethodPost, url, response); got.status != http.StatusBadGateway {
		t.Errorf("answer = %d %s", got.status, got.body)
	}
	status = http.StatusAccepted
	if got := request(t, http.MethodPost, url, response); got.status != http.StatusAccepted || got.body != "" {
		t.Errorf("answer = %d %s", got.status, got.body)
	}
}

func TestRetentionOfDeniedCalls(t *testing.T) {
	w := newWorld("http://127.0.0.1:1", "read")
	w.server.GatewayLogRetentionDays = proto.Int32(365)
	_, url := w.serve(t)
	request(t, http.MethodPost, url, callBody("read"), "Mcp-Name", "write") // refused before the server is looked up
	w.change(func() { w.key.Grants = nil })
	request(t, http.MethodPost, url, callBody("read"))
	request(t, http.MethodPost, strings.Replace(url, "/srv", "/other", 1), callBody("read"))
	for _, call := range w.recorded(t, 3) {
		want := 365 * 24 * time.Hour
		if call.GetServerId() == "other" {
			want = 30 * 24 * time.Hour
		}
		if got := call.GetExpiresAt().AsTime().Sub(call.GetStartedAt().AsTime()); (got-want).Abs() > 2*time.Hour || call.GetResult() != deniedCall {
			t.Errorf("%s %s is kept for %v, want %v", call.GetServerId(), call.GetErrorCode(), got, want)
		}
	}
}

// stall sends a request over HTTP/1 and does not read the answer.
func stall(t *testing.T, url, body string, size int) {
	t.Helper()
	address, path, _ := strings.Cut(strings.TrimPrefix(url, "http://"), "/")
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.(*net.TCPConn).SetReadBuffer(1024)
	fmt.Fprintf(conn, "POST /%s HTTP/1.1\r\nHost: x\r\nX-MCP-Key: %s\r\nContent-Length: %d\r\n\r\n%s", path, secret, size, body)
}

// stallHTTP2 does the same over HTTP/2, where a client can refuse even the first
// byte of an answer.
func stallHTTP2(t *testing.T, url, body string) {
	t.Helper()
	address, path, _ := strings.Cut(strings.TrimPrefix(url, "http://"), "/")
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_, _ = io.WriteString(conn, http2.ClientPreface)
	framer := http2.NewFramer(conn, conn)
	_ = framer.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: 0})
	var head bytes.Buffer
	enc := hpack.NewEncoder(&head)
	for _, field := range [][2]string{{":method", "POST"}, {":scheme", "http"}, {":authority", address}, {":path", "/" + path}, {"x-mcp-key", secret}} {
		_ = enc.WriteField(hpack.HeaderField{Name: field[0], Value: field[1]})
	}
	_ = framer.WriteHeaders(http2.HeadersFrameParam{StreamID: 1, BlockFragment: head.Bytes(), EndHeaders: true})
	_ = framer.WriteData(1, true, []byte(body))
	go func() { _, _ = io.Copy(io.Discard, conn) }()
}

// A client that does not read its answers must not keep its calls off the record.
func TestClientsThatDoNotRead(t *testing.T) {
	large := strings.Replace(okResult, "done", strings.Repeat("x", 30<<20), 1)
	denied := callBody(strings.Repeat("x", 5000))
	for name, tt := range map[string]struct {
		answer http.HandlerFunc
		send   func(t *testing.T, url string)
		result agentsv1.MCPGatewayCallResult
	}{
		"JSON":              {respond("application/json", large), func(t *testing.T, url string) { stall(t, url, callBody("read"), len(callBody("read"))) }, interrupted},
		"a stream":          {respond("text/event-stream", "data: "+large+"\n\n"), func(t *testing.T, url string) { stall(t, url, callBody("read"), len(callBody("read"))) }, interrupted},
		"HTTP/2":            {respond("text/event-stream", "data: "+okResult+"\n\n"), func(t *testing.T, url string) { stallHTTP2(t, url, callBody("read")) }, success}, // the server's whole answer was seen
		"HTTP/2, a refusal": {respond("application/json", okResult), func(t *testing.T, url string) { stallHTTP2(t, url, denied) }, deniedCall},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(newUpstream(t, tt.answer).URL, "read")
			g, url := w.serve(t)
			g.patience = 200 * time.Millisecond
			tt.send(t, url)
			if call := w.last(t, 1); call.GetResult() != tt.result {
				t.Errorf("record = %v %s", call.GetResult(), call.GetErrorCode())
			}
		})
		t.Run(name+", at a shutdown", func(t *testing.T) {
			w := newWorld(newUpstream(t, tt.answer).URL, "read")
			g, url := w.serve(t)
			g.patience = time.Hour
			tt.send(t, url)
			time.Sleep(300 * time.Millisecond) // until it is stuck
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			if err := g.Shutdown(ctx); err != nil {
				t.Error(err)
			}
			if call := w.last(t, 1); call.GetResult() != tt.result {
				t.Errorf("record = %v %s", call.GetResult(), call.GetErrorCode())
			}
		})
	}
}

func TestARequestThatNeverEndsDoesNotHoldUpAShutdown(t *testing.T) {
	w := newWorld("http://127.0.0.1:1", "read")
	g, url := w.serve(t)
	stall(t, url, `{"jsonrpc"`, 1000)
	time.Sleep(200 * time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := g.Shutdown(ctx); err != nil {
		t.Error(err)
	}
}

// The limits are for one request, not for the connection.
func TestAConnectionIsUsedAgain(t *testing.T) {
	w := newWorld(newUpstream(t, respond("application/json", okResult)).URL, "read")
	g, url := w.serve(t)
	g.patience = 100 * time.Millisecond
	reused := 0
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		if info.Reused {
			reused++
		}
	}})
	client := &http.Client{Transport: &http.Transport{}}
	for range 3 {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(callBody("read")))
		req.Header.Set("X-MCP-Key", secret)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if body, err := io.ReadAll(resp.Body); err != nil || string(body) != okResult {
			t.Errorf("answer = %s, %v", body, err)
		}
		_ = resp.Body.Close()
		time.Sleep(200 * time.Millisecond)
	}
	if reused != 2 {
		t.Errorf("the connection was used again %d times, want 2", reused)
	}
}
