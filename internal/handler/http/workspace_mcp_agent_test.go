package http

import (
	"context"
	"encoding/json"
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/mcpserver"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	apitokenmemory "go.orx.me/apps/butter/internal/repo/apitoken/memory"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	"go.orx.me/apps/butter/internal/runtime/automation"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// mcpRuntime fails to rebuild agents while err is set.
type mcpRuntime struct{ err error }

func (r *mcpRuntime) ReloadRunner(context.Context) error { return r.err }
func (*mcpRuntime) ReloadChannels(context.Context) error { return nil }

func TestWorkspaceMCPAgentEditor(t *testing.T) {
	ctx := t.Context()
	tokens := apitokenmemory.New()
	for token, scopes := range map[string][]string{
		"bt_agents":      {apitoken.MCPAgentWriteScope},
		"bt_automations": {apitoken.MCPAutomationWriteScope},
		"bt_both":        {apitoken.MCPAutomationWriteScope, apitoken.MCPAgentWriteScope},
		"bt_api":         {"api:*"},
	} {
		if err := tokens.Create(ctx, &agentsv1.APIToken{
			Id: token, WorkspaceId: "ws-a", Kind: agentsv1.APITokenKind_API_TOKEN_KIND_USER, Scopes: scopes,
		}, hashSecret(token)); err != nil {
			t.Fatal(err)
		}
	}
	store := configmemory.New()
	inline := &agentsv1.MCPServer{
		Name: "inline", Url: "https://mcp.example.test/secret-path", Headers: map[string]string{"Authorization": "secret-header"},
		Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
	}
	for ws, id := range map[string]string{"ws-a": "planner", "ws-b": "foreign"} {
		if _, err := store.CreateAgent(ctx, ws, &agentsv1.Agent{
			Name: id, AgentId: id, Type: agentsv1.AgentType_AGENT_TYPE_LLM, Description: "Plans work",
			Labels: map[string]string{"team": "a"}, Metadata: map[string]string{"api_key": "secret-metadata"},
			Config: &agentsv1.AgentConfig{
				Model: "model-a", Instruction: "Old instruction", McpServers: []*agentsv1.MCPServer{inline},
				McpServerIds: []string{"notion"}, McpCodeMode: true, Memory: &agentsv1.MemoryConfig{Enabled: true, TopK: proto.Int32(3)},
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	runtime := &mcpRuntime{}
	agents := application.NewAgentServiceServer(store)
	agents.SetRuntime(runtime)
	automations := application.NewAutomationServiceServer()
	automations.SetRepos(automation.NewMemoryDefinitionRepo(), nil, nil)
	workspaceMCP := mcpserver.NewService(store)
	workspaceMCP.SetAgentService(agents)
	workspaceMCP.SetAutomationService(automations)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AuthMiddleware(&config.AppConfig{}, nil, func() apitoken.Repository { return tokens }, nil))
	RegisterWorkspaceMCP(router, workspaceMCP.Handler(), nil)
	router.GET("/other-api", func(c *gin.Context) { c.Status(nethttp.StatusOK) })

	for path, want := range map[string]int{"/api/workspaces/ws-b/mcp": nethttp.StatusForbidden, "/other-api": nethttp.StatusUnauthorized} {
		req := httptest.NewRequest(nethttp.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer bt_agents")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s HTTP %d, want %d", path, rec.Code, want)
		}
	}

	server := httptest.NewServer(router)
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "workspace-mcp-test", Version: "1"}, nil)
	connectMCP := func(token mcpTestBearer) *mcp.ClientSession {
		t.Helper()
		session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint: server.URL + "/api/workspaces/ws-a/mcp", DisableStandaloneSSE: true, HTTPClient: &nethttp.Client{Transport: token},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		return session
	}
	update := func(session *mcp.ClientSession, agentID, version, changes string) (string, bool) {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "update_agent", Arguments: map[string]any{
			"agent_id": agentID, "expected_version": version, "changes": json.RawMessage(changes),
		}})
		if err != nil {
			return err.Error(), false
		}
		raw, err := json.Marshal(result)
		if err != nil || strings.Contains(string(raw), "secret-") {
			t.Fatalf("update_agent gave a secret away: %s, %v", raw, err)
		}
		return string(raw), !result.IsError
	}
	editor := connectMCP("bt_agents")
	version := func() string {
		t.Helper()
		result, err := editor.CallTool(ctx, &mcp.CallToolParams{Name: "get_agent", Arguments: map[string]string{"agent_id": "planner"}})
		if err != nil || result.IsError {
			t.Fatalf("get_agent: result=%+v, err=%v", result, err)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil || strings.Contains(string(raw), "secret-") {
			t.Fatalf("get_agent gave a secret away: %s, %v", raw, err)
		}
		var out struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || out.Version == "" {
			t.Fatalf("no version: %s, %v", raw, err)
		}
		return out.Version
	}
	stored := func() *agentsv1.Agent {
		t.Helper()
		agent, err := store.GetAgent(ctx, "ws-a", "planner")
		if err != nil {
			t.Fatal(err)
		}
		return agent
	}

	for token, want := range map[mcpTestBearer]struct{ agents, automations, files bool }{
		"bt_agents":      {agents: true},
		"bt_automations": {automations: true},
		"bt_both":        {agents: true, automations: true},
		"bt_api":         {files: true},
	} {
		session := connectMCP(token)
		listing, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		has := func(name string) bool {
			return slices.ContainsFunc(listing.Tools, func(tool *mcp.Tool) bool { return tool.Name == name })
		}
		if has("update_agent") != want.agents || has("update_automation") != want.automations || has("read_file") != want.files || !has("get_agent") {
			t.Errorf("%s: unexpected tools", token)
		}
		if !want.agents {
			if answer, ok := update(session, "planner", version(), `{"description":"x"}`); ok {
				t.Errorf("%s updated an agent: %s", token, answer)
			}
		}
	}

	before := stored()
	for name, tc := range map[string]struct{ agentID, version, changes string }{
		"another workspace's agent":   {"foreign", version(), `{"description":"x"}`},
		"no such agent":               {"nobody", version(), `{"description":"x"}`},
		"a version that is no number": {"planner", "latest", `{"description":"x"}`},
		"an older version":            {"planner", "-1", `{"description":"x"}`},
		"no change":                   {"planner", version(), `{}`},
		"no change of config":         {"planner", version(), `{"config":{}}`},
		"config cleared":              {"planner", version(), `{"config":null}`},
		"metadata":                    {"planner", version(), `{"metadata":{"api_key":"***"}}`},
		"inline MCP servers":          {"planner", version(), `{"config":{"mcp_servers":[]}}`},
		"exposure":                    {"planner", version(), `{"enable_agui":true}`},
		"type":                        {"planner", version(), `{"type":"AGENT_TYPE_LOOP"}`},
		"identity":                    {"planner", version(), `{"agent_id":"other"}`},
		"an unknown field":            {"planner", version(), `{"config":{"temperature":1}}`},
		"a field by its JSON name":    {"planner", version(), `{"displayName":"x"}`},
		"a value of another type":     {"planner", version(), `{"config":{"model":["a"]}}`},
		"what the service refuses":    {"planner", version(), `{"config":{"mcp_tool_search":true}}`},
	} {
		if answer, ok := update(editor, tc.agentID, tc.version, tc.changes); ok {
			t.Errorf("%s: %s", name, answer)
		}
	}
	runtime.err = errors.New("rebuilding agent: secret-dsn")
	if answer, ok := update(editor, "planner", version(), `{"config":{"mcp_server_ids":["gone"]}}`); ok || !strings.Contains(answer, "not applied") {
		t.Errorf("an agent that cannot be rebuilt: %s", answer)
	}
	runtime.err = nil
	after := stored()
	after.Version, after.UpdatedAt = before.GetVersion(), before.GetUpdatedAt()
	if !proto.Equal(before, after) {
		t.Fatalf("a refused update changed the agent from\n%v\nto\n%v", before, after)
	}

	stale := version()
	answer, ok := update(editor, "planner", stale, `{"description":"Plans all work","labels":null,"config":{"instruction":"New instruction","mcp_code_mode":false,"memory":{"enabled":true}}}`)
	if !ok || !strings.Contains(answer, "New instruction") {
		t.Fatalf("update_agent: %s", answer)
	}
	want := proto.Clone(before).(*agentsv1.Agent)
	want.Description, want.Labels = "Plans all work", nil
	want.Config.Instruction, want.Config.McpCodeMode, want.Config.Memory = "New instruction", false, &agentsv1.MemoryConfig{Enabled: true}
	got := stored()
	got.Version, got.UpdatedAt = want.GetVersion(), want.GetUpdatedAt()
	if !proto.Equal(want, got) {
		t.Fatalf("stored\n%v\nwant\n%v", got, want)
	}
	if answer, ok := update(editor, "planner", stale, `{"description":"x"}`); ok || !strings.Contains(answer, "call get_agent and retry") {
		t.Fatalf("an update of what was read before the last one: %s", answer)
	}
}
