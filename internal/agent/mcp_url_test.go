package agent

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// secretServer is a real MCP server with sessions and a key in its URL. Its tools
// fail. It answers with *broken once that is set.
func secretServer(t *testing.T) (srv *agentsv1.MCPServer, broken *http.HandlerFunc) {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	schema := map[string]any{"type": "object"}
	server.AddTool(&mcp.Tool{Name: "fail", InputSchema: schema}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "open " + srv.GetUrl()}}}, nil
	})
	server.AddTool(&mcp.Tool{Name: "refuse", InputSchema: schema}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return nil, errors.New("open " + srv.GetUrl())
	})
	broken = new(http.HandlerFunc)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *broken != nil {
			(*broken)(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(site.Close)
	t.Cleanup(site.CloseClientConnections)
	return &agentsv1.MCPServer{Name: "srv", Url: site.URL + "/mcp/SECRET?api_key=SECRET", Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP}, broken
}

func callMCPTool(t *testing.T, tl tool.Tool) error {
	t.Helper()
	_, err := tl.(interface {
		Run(agent.Context, any) (map[string]any, error)
	}).Run(mcpToolContext{ctx: t.Context()}, map[string]any{})
	if err == nil {
		t.Fatal("the tool did not fail")
	}
	return err
}

func TestErrorsDoNotShowTheURLOfAServer(t *testing.T) {
	gone := func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
	moved := func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1"+r.URL.String(), http.StatusPermanentRedirect)
	}
	for name, answer := range map[string]http.HandlerFunc{
		"gone":  gone,
		"moved": moved,
		// ADK connects again, and does not wrap what goes wrong with that.
		"restarted and moved": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Mcp-Session-Id") != "" {
				http.Error(w, "no such session", http.StatusNotFound)
				return
			}
			moved(w, r)
		},
	} {
		t.Run(name, func(t *testing.T) {
			var logged bytes.Buffer // ADK's own
			defer log.SetOutput(log.Writer())
			log.SetOutput(&logged)

			srv, broken := secretServer(t)
			set, err := buildMCPToolsets(t.Context(), []*agentsv1.MCPServer{srv}, nil)
			if err != nil {
				t.Fatal(err)
			}
			tools, err := set.Tools(testReadonlyContext{t.Context()})
			if err != nil || len(tools) != 2 {
				t.Fatalf("Tools = %v, %v", tools, err)
			}
			// What a tool answers is its own.
			for _, tl := range tools {
				if err := callMCPTool(t, tl); !strings.Contains(err.Error(), "open "+srv.GetUrl()) {
					t.Errorf("the answer of %s was changed: %v", tl.Name(), err)
				}
			}
			*broken = answer
			errs := map[string]error{"call": callMCPTool(t, tools[0]), "another call": callMCPTool(t, tools[0])}
			_, errs["list"] = set.entries[0].toolset.Tools(testReadonlyContext{t.Context()})
			_, errs["probe"] = ProbeMCPServer(t.Context(), srv)
			address, _, _ := strings.Cut(srv.GetUrl(), "/mcp/")
			for what, err := range errs {
				if err == nil || strings.Contains(err.Error(), "SECRET") {
					t.Errorf("%s: %v, want an error without the key", what, err)
				}
			}
			if !strings.Contains(errs["probe"].Error(), address) {
				t.Errorf("the probe does not name the address: %v", errs["probe"])
			}
			if err := set.Close(); err != nil && strings.Contains(err.Error(), "SECRET") {
				t.Errorf("Close: %v", err)
			}
			if strings.Contains(logged.String(), "SECRET") {
				t.Errorf("logged: %s", logged.String())
			}
		})
	}
}

// With a timeout, the requests go through a transport of this package, too.
func TestHeadersDoNotFollowARedirect(t *testing.T) {
	for _, timeout := range []int32{0, 5} {
		for _, transport := range []agentsv1.MCPServerTransport{
			agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
			agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_SSE,
		} {
			var sent atomic.Int32
			away := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent.Add(1) }))
			defer away.Close()
			home := httptest.NewServer(http.RedirectHandler(away.URL, http.StatusTemporaryRedirect))
			defer home.Close()
			_, err := ProbeMCPServer(t.Context(), &agentsv1.MCPServer{
				Url: home.URL, Transport: transport, TimeoutSeconds: timeout, Headers: map[string]string{"X-Key": "key"},
			})
			if err == nil || sent.Load() > 0 {
				t.Errorf("%v with a timeout of %d: %v, and the other address got %d requests", transport, timeout, err, sent.Load())
			}
		}
	}
}
