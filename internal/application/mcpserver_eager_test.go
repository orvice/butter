package application

import (
	"strings"
	"testing"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestValidateMCPServerConfigEagerTools(t *testing.T) {
	server := func(eager ...string) *agentsv1.MCPServer {
		return &agentsv1.MCPServer{
			Name:       "docs",
			Url:        "https://mcp.example.com",
			Transport:  agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
			EagerTools: eager,
		}
	}
	if err := validateMCPServerConfig(server()); err != nil {
		t.Errorf("no eager tools: %v", err)
	}
	if err := validateMCPServerConfig(server("search", "read.page")); err != nil {
		t.Errorf("named eager tools: %v", err)
	}
	for _, eager := range [][]string{{""}, {"search", "  "}} {
		err := validateMCPServerConfig(server(eager...))
		if err == nil || !strings.Contains(err.Error(), "eager_tools") {
			t.Errorf("eager_tools %q: err = %v, want an eager_tools error", eager, err)
		}
	}
}
