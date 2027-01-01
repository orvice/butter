package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// secretServer is a real MCP server with a key in its URL. Its tool fails, and
// down makes the server answer like one that is gone.
func secretServer(t *testing.T) (srv *agentsv1.MCPServer, down func()) {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "fail"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "no such page: " + srv.GetUrl()}}}, nil, nil
	})
	gone := false
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gone {
			panic(http.ErrAbortHandler)
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(site.Close)
	srv = &agentsv1.MCPServer{Name: "srv", Url: site.URL + "/mcp/SECRET?api_key=SECRET", Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP}
	return srv, func() { gone = true }
}

func TestErrorsDoNotShowTheURLOfAServer(t *testing.T) {
	srv, down := secretServer(t)
	set, err := buildMCPToolsets(t.Context(), []*agentsv1.MCPServer{srv}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := set.Tools(testReadonlyContext{t.Context()})
	if err != nil || len(tools) != 1 {
		t.Fatalf("Tools = %v, %v", tools, err)
	}
	call := func() error {
		_, err := tools[0].(interface {
			tool.Tool
			Run(agent.Context, any) (map[string]any, error)
		}).Run(mcpToolContext{ctx: t.Context()}, map[string]any{})
		if err == nil {
			t.Fatal("the tool did not fail")
		}
		return err
	}
	// What a tool answers is its own.
	if err := call(); !strings.Contains(err.Error(), "no such page: "+srv.GetUrl()) {
		t.Errorf("the tool's answer was changed: %v", err)
	}
	down()
	_, listing := urlHidingToolset{set.entries[0].toolset.(urlHidingToolset).Toolset, srv}.Tools(testReadonlyContext{t.Context()})
	_, probe := ProbeMCPServer(t.Context(), srv)
	address, _, _ := strings.Cut(srv.GetUrl(), "/mcp/")
	for name, err := range map[string]error{"call": call(), "list": listing, "probe": probe} {
		if err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), address) {
			t.Errorf("%s: %v, want an error that names %s and no key", name, err, address)
		}
	}
	if err := set.Close(); err != nil && strings.Contains(err.Error(), "SECRET") {
		t.Errorf("Close: %v", err)
	}
}
