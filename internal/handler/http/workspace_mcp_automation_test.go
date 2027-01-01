package http

import (
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/mcpserver"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	apitokenmemory "go.orx.me/apps/butter/internal/repo/apitoken/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/runtime/automation"
	wsctx "go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type mcpTestBearer string

func (token mcpTestBearer) RoundTrip(r *nethttp.Request) (*nethttp.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+string(token))
	return nethttp.DefaultTransport.RoundTrip(req)
}

func TestWorkspaceMCPAutomationEditor(t *testing.T) {
	ctx := t.Context()
	store := apitokenmemory.New()
	for token, scope := range map[string]string{"bt_editor": apitoken.MCPAutomationWriteScope, "bt_api": "api:*"} {
		if err := store.Create(ctx, &agentsv1.APIToken{
			Id: token, WorkspaceId: "ws-a", Kind: agentsv1.APITokenKind_API_TOKEN_KIND_USER, Scopes: []string{scope},
		}, hashSecret(token)); err != nil {
			t.Fatal(err)
		}
	}
	repo := automation.NewMemoryDefinitionRepo()
	webhook := &agentsv1.AutomationCallWebhookStep{
		Url: "https://example.test/secret-url", Headers: map[string]string{"Authorization": "secret-header"},
		PayloadJson: `{"value":"secret-payload"}`,
	}
	a := &agentsv1.Automation{
		Name: "daily", WorkspaceId: "ws-a", Enabled: true,
		Trigger: &agentsv1.AutomationTrigger{Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL},
		Steps: []*agentsv1.AutomationStep{
			{Name: "notify", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK, CallWebhook: webhook},
			{Name: "summarize", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT,
				InvokeAgent: &agentsv1.AutomationInvokeAgentStep{AgentId: "agent-1", Input: "Old prompt"}},
		},
	}
	if err := repo.Create(ctx, a); err != nil {
		t.Fatal(err)
	}
	service := application.NewAutomationServiceServer()
	service.SetRepos(repo, nil, nil)
	workspaceMCP := mcpserver.NewService(nil)
	workspaceMCP.SetAutomationService(service)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AuthMiddleware(&config.AppConfig{}, nil, func() apitoken.Repository { return store }, nil))
	RegisterWorkspaceMCP(router, workspaceMCP.Handler(), nil)
	router.GET("/other-api", func(c *gin.Context) { c.Status(nethttp.StatusOK) })

	for path, want := range map[string]int{"/api/workspaces/ws-b/mcp": nethttp.StatusForbidden, "/other-api": nethttp.StatusUnauthorized} {
		req := httptest.NewRequest(nethttp.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer bt_editor")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s HTTP %d, want %d", path, rec.Code, want)
		}
	}

	server := httptest.NewServer(router)
	defer server.Close()
	endpoint := server.URL + "/api/workspaces/ws-a/mcp"
	client := mcp.NewClient(&mcp.Implementation{Name: "workspace-mcp-test", Version: "1"}, nil)
	connectMCP := func(token mcpTestBearer) *mcp.ClientSession {
		t.Helper()
		session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint: endpoint, DisableStandaloneSSE: true, HTTPClient: &nethttp.Client{Transport: token},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		return session
	}
	editor, reader := connectMCP("bt_editor"), connectMCP("bt_api")
	for session, canEdit := range map[*mcp.ClientSession]bool{editor: true, reader: false} {
		listing, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, 0, len(listing.Tools))
		for _, tool := range listing.Tools {
			names = append(names, tool.Name)
		}
		if slices.Contains(names, "read_file") == canEdit || slices.Contains(names, "update_automation") != canEdit {
			t.Fatalf("editor=%t: unexpected tools %v", canEdit, names)
		}
		for _, name := range []string{"workspace_info", "list_agents", "get_agent", "list_mcp_servers", "list_automations", "get_automation"} {
			if !slices.Contains(names, name) {
				t.Fatalf("missing %s from %v", name, names)
			}
		}
	}
	call := func(name string, args any, wantError bool) *mcp.CallToolResult {
		t.Helper()
		result, err := editor.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || result.IsError != wantError {
			t.Fatalf("%s: result=%+v, err=%v, want tool error %t", name, result, err, wantError)
		}
		return result
	}
	get := func(session *mcp.ClientSession) string {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_automation", Arguments: map[string]string{"name": a.GetName()}})
		if err != nil || result.IsError {
			t.Fatalf("get_automation: result=%+v, err=%v", result, err)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil || strings.Contains(string(raw), "secret-") {
			t.Fatalf("get_automation exposed webhook details or failed to encode: %s, %v", raw, err)
		}
		var out struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || out.Version == "" {
			t.Fatalf("missing version: %s, %v", raw, err)
		}
		return out.Version
	}
	call("list_automations", map[string]string{}, false)
	stale := get(reader)
	args := func(version string, changes string) map[string]any {
		return map[string]any{"name": a.GetName(), "expected_version": version, "changes": json.RawMessage(changes)}
	}
	if result, err := reader.CallTool(ctx, &mcp.CallToolParams{
		Name: "update_automation", Arguments: args(stale, `{"enabled":false}`),
	}); err == nil && !result.IsError {
		t.Fatal("general API token updated the automation through MCP")
	}
	a.Steps[1].InvokeAgent.Input = "Dashboard prompt"
	if _, err := service.UpdateAutomation(wsctx.WithID(ctx, "ws-a"), connect.NewRequest(&agentsv1.UpdateAutomationRequest{Automation: a})); err != nil {
		t.Fatal(err)
	}
	call("update_automation", args(stale, `{"enabled":false}`), true)
	current := get(editor)
	call("update_automation", args(current, `{"steps":[]}`), true)
	call("update_automation", args(current, `{"steps":[{"name":"notify","type":"AUTOMATION_STEP_TYPE_CALL_WEBHOOK","call_webhook":{"url":"https://elsewhere.test"}}]}`), true)
	result := call("update_automation", args(current, `{"enabled":false}`), false)
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil || strings.Contains(string(raw), "secret-") || !strings.Contains(string(raw), `"enabled":false`) {
		t.Fatalf("bad update output: %s, %v", raw, err)
	}
	current = get(editor)
	call("update_automation", args(current, `{"steps":[
        {"name":"summarize","type":"AUTOMATION_STEP_TYPE_INVOKE_AGENT","invoke_agent":{"agent_id":"agent-1","input":"Dashboard prompt"}},
        {"name":"notify","type":"AUTOMATION_STEP_TYPE_CALL_WEBHOOK","policy":{"timeout":"5s"}}
    ]}`), false)

	stored, version, err := repo.GetVersioned(ctx, "ws-a", a.GetName())
	if err != nil || version == current || stored.GetEnabled() {
		t.Fatalf("saved version=%q, previous=%q, automation=%v, err=%v", version, current, stored, err)
	}
	steps := stored.GetSteps()
	if steps[0].GetInvokeAgent().GetInput() != "Dashboard prompt" ||
		!proto.Equal(steps[1].GetCallWebhook(), webhook) || steps[1].GetPolicy().GetTimeout().GetSeconds() != 5 {
		t.Fatal("step reorder did not preserve the prompt and webhook configuration")
	}

	// The agent has to learn which limit refuses the automation, and that trying
	// again does not help.
	limits := quotamemory.New()
	if _, err := limits.Change(ctx, "", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS: {Max: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	repo.SetLimits(limits)
	result = call("create_automation", json.RawMessage(`{"name":"one too many","trigger":{"type":"AUTOMATION_TRIGGER_TYPE_MANUAL"},
		"steps":[{"name":"summarize","type":"AUTOMATION_STEP_TYPE_INVOKE_AGENT","invoke_agent":{"agent_id":"agent-1","input":"x"}}]}`), true)
	if text := result.Content[0].(*mcp.TextContent).Text; text != "limit reached: at most 1 automations per workspace, and 1 are in use" {
		t.Errorf("create_automation at the limit: %s", text)
	}
}
