package mcphttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"go.orx.me/apps/butter/internal/netguard"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	streamable = agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP
	sse        = agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_SSE
)

// site is a server that records what it was sent.
type site struct {
	*httptest.Server
	mu   sync.Mutex
	seen []*http.Request
}

func newSite(t *testing.T, start func(http.Handler) *httptest.Server, h http.HandlerFunc) *site {
	s := &site{}
	s.Server = start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen = append(s.seen, r)
		s.mu.Unlock()
		if h != nil {
			h(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *site) requests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen
}

func TestARedirectTakesNothingToAnotherAddress(t *testing.T) {
	away := newSite(t, httptest.NewServer, nil)
	awayTLS := newSite(t, httptest.NewTLSServer, nil)
	otherName := func(s *site) string { return strings.Replace(s.URL, "127.0.0.1", "localhost", 1) }
	for name, tc := range map[string]struct {
		from func(http.Handler) *httptest.Server
		to   func(home *site) string
		at   *site
	}{
		"another port":            {httptest.NewServer, func(*site) string { return away.URL }, away},
		"another host":            {httptest.NewServer, otherName, nil},
		"https to http elsewhere": {httptest.NewTLSServer, func(*site) string { return away.URL }, away},
		"another https":           {httptest.NewTLSServer, func(*site) string { return awayTLS.URL }, awayTLS},
	} {
		for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
			for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect} {
				t.Run(fmt.Sprint(name, " ", method, " ", status), func(t *testing.T) {
					var home *site
					home = newSite(t, tc.from, func(w http.ResponseWriter, r *http.Request) {
						if r.URL.Path == "/mcp" {
							http.Redirect(w, r, tc.to(home)+"/there", status)
						}
					})
					client := Client(&agentsv1.MCPServer{Url: home.URL + "/mcp", Transport: streamable},
						WithHeaders(map[string]string{"X-Key": "k"}, home.Client().Transport))
					req, _ := http.NewRequestWithContext(t.Context(), method, home.URL+"/mcp", strings.NewReader("{}"))
					resp, err := client.Do(req)
					if method != http.MethodPost {
						// The MCP SDK does without a stream if that is the answer.
						if err != nil || resp.StatusCode != status {
							t.Fatalf("%s = %v, %v, want the redirect itself", method, resp, err)
						}
						resp.Body.Close()
					} else if !errors.Is(err, netguard.ErrElsewhere) {
						t.Errorf("%s: %v, want ErrElsewhere", method, err)
					}
					if n := len(home.requests()); n != 1 || home.requests()[0].Header.Get("X-Key") != "k" {
						t.Errorf("the server got %d requests, want one with its header", n)
					}
					if tc.at != nil && len(tc.at.requests()) > 0 {
						t.Errorf("the other address was sent %v", tc.at.requests()[0].Header)
					}
				})
			}
		}
	}
}

// A server behind a proxy that ends TLS redirects to http, often to add a slash.
func TestARedirectToHTTPStaysHTTPS(t *testing.T) {
	for _, transport := range []agentsv1.MCPServerTransport{streamable, sse} {
		for _, method := range []string{http.MethodPost, http.MethodGet} {
			var home *site
			home = newSite(t, httptest.NewTLSServer, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/mcp" {
					http.Redirect(w, r, "http://"+r.Host+"/mcp/?a=b", http.StatusTemporaryRedirect)
				}
			})
			client := Client(&agentsv1.MCPServer{Url: home.URL + "/mcp", Transport: transport}, WithHeaders(map[string]string{"X-Key": "k"}, home.Client().Transport))
			req, _ := http.NewRequestWithContext(t.Context(), method, home.URL+"/mcp", strings.NewReader("{}"))
			resp, err := client.Do(req)
			if err != nil {
				t.Errorf("%s over %v: %v", method, transport, err)
				continue
			}
			resp.Body.Close()
			last := home.requests()[len(home.requests())-1]
			if len(home.requests()) != 2 || last.TLS == nil || last.URL.String() != "/mcp/?a=b" || last.Header.Get("X-Key") != "k" {
				t.Errorf("%s over %v: %d requests, the last for %s", method, transport, len(home.requests()), last.URL)
			}
		}
	}
}

func TestARedirectWithinTheAddressIsFollowed(t *testing.T) {
	var home *site
	home = newSite(t, httptest.NewServer, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" {
			http.Redirect(w, r, "/mcp/", http.StatusPermanentRedirect)
			return
		}
		body, _ := io.ReadAll(r.Body)
		fmt.Fprint(w, r.Header.Get("X-Key"), string(body))
	})
	for _, transport := range []agentsv1.MCPServerTransport{streamable, sse} {
		client := Client(&agentsv1.MCPServer{Url: home.URL + "/mcp", Transport: transport}, WithHeaders(map[string]string{"X-Key": "k"}, http.DefaultTransport))
		resp, err := client.Post(home.URL+"/mcp", "text/plain", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "k{}" {
			t.Errorf("%v: got %q, want the header and the body again", transport, body)
		}
	}
	// And not without end.
	loop := newSite(t, httptest.NewServer, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mcp", http.StatusTemporaryRedirect)
	})
	if _, err := Client(&agentsv1.MCPServer{Url: loop.URL, Transport: streamable}, http.DefaultTransport).Get(loop.URL); err == nil || len(loop.requests()) > 10 {
		t.Errorf("a loop: %v after %d requests", err, len(loop.requests()))
	}
}

func newMCPServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "echo"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "fine"}}}, nil, nil
	})
	return srv
}

// Some servers send a browser to their website, and the MCP SDK, which asks for
// a stream with a GET, along with it.
func TestASessionOutlivesAWebsiteBehindGET(t *testing.T) {
	website := newSite(t, httptest.NewServer, nil)
	server := newMCPServer()
	// A session of the protocol that still has the GET.
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	home := newSite(t, httptest.NewServer, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.Redirect(w, r, website.URL, http.StatusFound)
			return
		}
		handler.ServeHTTP(w, r)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	transport := &mcp.StreamableClientTransport{Endpoint: home.URL, HTTPClient: Client(&agentsv1.MCPServer{Url: home.URL, Transport: streamable}, http.DefaultTransport)}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, transport, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	gets := func() (n int) {
		for _, r := range home.requests() {
			if r.Method == http.MethodGet {
				n++
			}
		}
		return n
	}
	for gets() == 0 && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "echo"}); err != nil {
		t.Errorf("the session ended: %v", err)
	}
	if gets() != 1 || len(website.requests()) > 0 {
		t.Errorf("%d GETs, and the website got %d", gets(), len(website.requests()))
	}
}

// Over SSE the server says where messages go.
func TestAnSSEServerCannotSendMessagesElsewhere(t *testing.T) {
	away := newSite(t, httptest.NewServer, nil)
	home := newSite(t, httptest.NewServer, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: endpoint\ndata: %s/messages\n\n", away.URL)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	transport := &mcp.SSEClientTransport{Endpoint: home.URL, HTTPClient: Client(&agentsv1.MCPServer{Url: home.URL, Transport: sse}, WithHeaders(map[string]string{"X-Key": "k"}, http.DefaultTransport))}
	if _, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, transport, nil); err == nil || ctx.Err() != nil {
		t.Errorf("Connect: %v, want an error at once", err)
	}
	if n := len(away.requests()); n > 0 {
		t.Errorf("the other address got %d requests", n)
	}
	// A redirect of the stream itself is an error, too, and says where it leads.
	moved := newSite(t, httptest.NewServer, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, away.URL, http.StatusFound) })
	_, err := Client(&agentsv1.MCPServer{Url: moved.URL, Transport: sse}, http.DefaultTransport).Get(moved.URL)
	if !errors.Is(err, netguard.ErrElsewhere) || !strings.Contains(err.Error(), away.URL) || len(away.requests()) > 0 {
		t.Errorf("GET: %v", err)
	}
}

// ADK logs an error of the DELETE that ends a session, with the URL in it.
func TestAFailedDELETEIsNotAnError(t *testing.T) {
	gone := newSite(t, httptest.NewServer, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	client := Client(&agentsv1.MCPServer{Url: gone.URL, Transport: streamable}, http.DefaultTransport)
	for method, failed := range map[string]bool{http.MethodDelete: false, http.MethodPost: true} {
		req, _ := http.NewRequestWithContext(t.Context(), method, gone.URL, nil)
		resp, err := client.Do(req)
		if (err != nil) != failed || !failed && resp.StatusCode != http.StatusBadGateway {
			t.Errorf("%s = %v, %v", method, resp, err)
		}
		if err == nil {
			resp.Body.Close()
		}
	}
}

func TestHeadersStayOffTheCallersRequest(t *testing.T) {
	home := newSite(t, httptest.NewServer, nil)
	req, _ := http.NewRequest(http.MethodGet, home.URL, nil)
	if _, err := WithHeaders(map[string]string{"X-Key": "k"}, http.DefaultTransport).RoundTrip(req); err != nil || len(req.Header) > 0 {
		t.Errorf("RoundTrip: %v, and the request has %v", err, req.Header)
	}
}

func TestHideURL(t *testing.T) {
	srv := &agentsv1.MCPServer{Url: "https://token@mcp.example.com/mcp/SECRET?api_key=SECRET"}
	for text, want := range map[string]string{
		`Post "https://mcp.example.com/mcp/SECRET?api_key=SECRET": dial tcp: no such host`:     `Post "https://mcp.example.com": dial tcp: no such host`,
		`Post "https://token:xxxxx@mcp.example.com/mcp/SECRET": EOF`:                           `Post "https://mcp.example.com": EOF`,
		`twice https://mcp.example.com/a/SECRET and HTTPS://MCP.example.com:443/b?SECRET here`: `twice https://mcp.example.com and https://mcp.example.com here`,
		`parse "https://mcp.example.com/%zz": invalid URL escape "%zz"`:                        `parse "https://mcp.example.com": invalid URL escape "%zz"`,
		`see https://docs.example.com/errors/42?x=1`:                                           `see https://docs.example.com/errors/42?x=1`,
		`context deadline exceeded`:                                                            `context deadline exceeded`,
		`Post "https://mcp.example.com/mcp?a='b'&k=<SECRET> \"SECRET\"": EOF`:                  `Post "https://mcp.example.com": EOF`,
		`see "https://docs.example.com/it's <here>"`:                                           `see "https://docs.example.com/it's <here>"`,
		`parse "https://key@mcp.example.com:x/messages?k=SECRET": invalid port`:                `parse "https://mcp.example.com:x": invalid port`,
	} {
		err := errors.New(text)
		got := HideURL(fmt.Errorf("connect: %w", err), srv)
		if got.Error() != "connect: "+want {
			t.Errorf("HideURL(%q) = %q, want %q", text, got, want)
		}
		if !errors.Is(got, err) {
			t.Errorf("HideURL(%q) is another error", text)
		}
	}
	// The same server with and without encryption.
	for _, schemes := range [][2]string{{"http", "https"}, {"https", "http"}} {
		got := HideURL(fmt.Errorf("Post %q: EOF", schemes[1]+"://mcp.example.com/mcp/SECRET"), &agentsv1.MCPServer{Url: schemes[0] + "://mcp.example.com/mcp"})
		if want := fmt.Sprintf("Post %q: EOF", schemes[1]+"://mcp.example.com"); got.Error() != want {
			t.Errorf("HideURL = %q, want %q", got, want)
		}
	}
	if err := HideURL(nil, srv); err != nil {
		t.Errorf("HideURL(nil) = %v", err)
	}
	// The address a server led to can have its keys in it, too.
	left := fmt.Errorf(`Post "https://www.example.com/mcp/SECRET?api_key=SECRET": %w`, fmt.Errorf("https://mcp.example.com leads to https://www.example.com, which %w", netguard.ErrElsewhere))
	for _, err := range []error{left, errors.New(left.Error())} { // ADK does not always wrap it
		if got := HideURL(err, srv); strings.Contains(got.Error(), "SECRET") || !strings.HasPrefix(got.Error(), `Post "https://www.example.com": https://mcp.example.com leads to https://www.example.com,`) {
			t.Errorf("HideURL = %q", got)
		}
	}
}

func TestAServerWithoutAURL(t *testing.T) {
	for _, transport := range []agentsv1.MCPServerTransport{streamable, sse} {
		if _, err := Client(&agentsv1.MCPServer{Transport: transport}, http.DefaultTransport).Get(""); err == nil || !strings.Contains(err.Error(), "enter them again") {
			t.Errorf("%v: %v, want to be told what to do", transport, err)
		}
	}
}
