package http

import (
	"context"
	"encoding/json"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/mcpserver"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	apitokenmemory "go.orx.me/apps/butter/internal/repo/apitoken/memory"
	"go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/runner"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type mcpRunner struct{}

func (mcpRunner) ResolveAgentRef(_, agentID string) (string, bool) { return agentID, true }

func (mcpRunner) RunTurnSSE(context.Context, string, []*genai.Part, string, *agentsv1.ContextInfo, runner.EventCallback, runner.CompactionCallback) (*runner.TurnResult, error) {
	return &runner.TurnResult{Output: "agent finished"}, nil
}

type mcpHTTP struct{}

func (mcpHTTP) Do(req *nethttp.Request) (*nethttp.Response, error) {
	return &nethttp.Response{
		StatusCode: nethttp.StatusOK, Body: io.NopCloser(strings.NewReader("secret-response")),
		Header: make(nethttp.Header), Request: req,
	}, nil
}

// The workspace MCP creates, runs and inspects automations through the same
// AutomationService the Dashboard uses, so both see the same runs.
func TestWorkspaceMCPAutomationCreateRunAndRuns(t *testing.T) {
	ctx := t.Context()
	store := apitokenmemory.New()
	for token, scope := range map[string]string{"bt_editor": apitoken.MCPAutomationWriteScope, "bt_api": "api:*"} {
		if err := store.Create(ctx, &agentsv1.APIToken{
			Id: token, WorkspaceId: "ws-a", Kind: agentsv1.APITokenKind_API_TOKEN_KIND_USER, Scopes: []string{scope},
		}, hashSecret(token)); err != nil {
			t.Fatal(err)
		}
	}
	defRepo := automation.NewMemoryDefinitionRepo()
	runRepo := automation.NewMemoryRunRepo()
	stepRepo := automation.NewMemoryStepRunRepo()
	engine := automation.NewEngine(defRepo, runRepo, stepRepo, automation.EngineOptions{Runner: mcpRunner{}, HTTPClient: mcpHTTP{}})
	service := application.NewAutomationServiceServer()
	service.SetRepos(defRepo, runRepo, stepRepo)
	service.SetEngine(engine)

	// A webhook automation configured in the Dashboard: its step I/O is a credential.
	if err := defRepo.Create(ctx, &agentsv1.Automation{
		Name: "hook", WorkspaceId: "ws-a", Enabled: true,
		Trigger: &agentsv1.AutomationTrigger{Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL},
		Steps: []*agentsv1.AutomationStep{{
			Name: "call", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK,
			CallWebhook: &agentsv1.AutomationCallWebhookStep{Url: "https://example.test/secret-url", PayloadJson: `{"v":"secret-payload"}`},
		}},
		Delivery: &agentsv1.AutomationDelivery{
			Type: agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_WEBHOOK, WebhookUrl: "https://example.test/secret-delivery",
		},
	}); err != nil {
		t.Fatal(err)
	}

	workspaceMCP := mcpserver.NewService(nil)
	workspaceMCP.SetAutomationService(service)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AuthMiddleware(&config.AppConfig{}, nil, func() apitoken.Repository { return store }, nil))
	RegisterWorkspaceMCP(router, workspaceMCP.Handler(), nil)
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
	editor, reader := connectMCP("bt_editor"), connectMCP("bt_api")

	listing, err := reader.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var readerTools []string
	for _, tool := range listing.Tools {
		readerTools = append(readerTools, tool.Name)
	}
	for _, name := range []string{"list_automation_runs", "get_automation_run"} {
		if !slices.Contains(readerTools, name) {
			t.Fatalf("reader token is missing %s: %v", name, readerTools)
		}
	}
	for _, name := range []string{"create_automation", "run_automation", "update_automation"} {
		if slices.Contains(readerTools, name) {
			t.Fatalf("reader token can see write tool %s", name)
		}
	}

	call := func(session *mcp.ClientSession, name string, args any, wantError bool) map[string]any {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || result.IsError != wantError {
			t.Fatalf("%s: result=%+v, err=%v, want tool error %t", name, result, err, wantError)
		}
		raw, _ := json.Marshal(result.StructuredContent)
		if strings.Contains(string(raw), "secret-") {
			t.Fatalf("%s exposed webhook details: %s", name, raw)
		}
		out, _ := result.StructuredContent.(map[string]any)
		return out
	}

	// Create a scheduled agent automation through MCP.
	created := call(editor, "create_automation", map[string]any{
		"name":    "nightly",
		"trigger": map[string]any{"type": "AUTOMATION_TRIGGER_TYPE_SCHEDULE", "schedule": map[string]any{"schedule": "0 2 * * *", "timezone": "UTC"}},
		"steps": []any{map[string]any{
			"name": "ask", "type": "AUTOMATION_STEP_TYPE_INVOKE_AGENT", "invoke_agent": map[string]any{"agent_id": "agent-1", "input": "go"},
		}},
		"notify_on": "AUTOMATION_NOTIFY_ON_FAILURE",
	}, false)
	if created == nil {
		t.Fatal("create_automation returned no automation")
	}
	stored, err := defRepo.Get(ctx, "ws-a", "nightly")
	if err != nil || stored.GetNotifyOn() != agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_FAILURE || !stored.GetEnabled() {
		t.Fatalf("stored automation = %v, err %v", stored, err)
	}
	// Duplicate names, bad schedules, webhook config and unknown fields are rejected.
	call(editor, "create_automation", map[string]any{
		"name": "nightly", "trigger": map[string]any{"type": "AUTOMATION_TRIGGER_TYPE_MANUAL"},
		"steps": []any{map[string]any{"name": "ask", "type": "AUTOMATION_STEP_TYPE_INVOKE_AGENT", "invoke_agent": map[string]any{"agent_id": "a"}}},
	}, true)
	call(editor, "create_automation", map[string]any{
		"name":    "bad-cron",
		"trigger": map[string]any{"type": "AUTOMATION_TRIGGER_TYPE_SCHEDULE", "schedule": map[string]any{"schedule": "nope", "timezone": "UTC"}},
		"steps":   []any{map[string]any{"name": "ask", "type": "AUTOMATION_STEP_TYPE_INVOKE_AGENT", "invoke_agent": map[string]any{"agent_id": "a"}}},
	}, true)
	call(editor, "create_automation", map[string]any{
		"name": "hooky", "trigger": map[string]any{"type": "AUTOMATION_TRIGGER_TYPE_MANUAL"},
		"steps": []any{map[string]any{"name": "w", "type": "AUTOMATION_STEP_TYPE_CALL_WEBHOOK", "call_webhook": map[string]any{"url": "https://x.test"}}},
	}, true)
	call(editor, "create_automation", map[string]any{
		"name": "hooky2", "trigger": map[string]any{"type": "AUTOMATION_TRIGGER_TYPE_MANUAL"},
		"steps":    []any{map[string]any{"name": "ask", "type": "AUTOMATION_STEP_TYPE_INVOKE_AGENT", "invoke_agent": map[string]any{"agent_id": "a"}}},
		"delivery": map[string]any{"type": "AUTOMATION_DELIVERY_TYPE_WEBHOOK", "webhook_url": "https://x.test"},
	}, true)
	call(editor, "create_automation", map[string]any{"name": "x", "workspace_id": "ws-b"}, true)

	// A reader cannot start runs.
	if result, err := reader.CallTool(ctx, &mcp.CallToolParams{Name: "run_automation", Arguments: map[string]any{"name": "nightly"}}); err == nil && !result.IsError {
		t.Fatal("general API token started a run through MCP")
	}

	// Run now, then follow the same run id through the run tools.
	started := call(editor, "run_automation", map[string]any{"name": "nightly"}, false)
	run, _ := started["run"].(map[string]any)
	runID, _ := run["id"].(string)
	if runID == "" {
		t.Fatalf("run_automation returned no run id: %v", started)
	}
	waitRun := func(id string) map[string]any {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			out := call(reader, "get_automation_run", map[string]any{"run_id": id}, false)
			r, _ := out["run"].(map[string]any)
			if status, _ := r["status"].(string); status != "" && status != "AUTOMATION_RUN_STATUS_RUNNING" {
				return out
			}
			if time.Now().After(deadline) {
				t.Fatalf("run %s did not finish", id)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	got := waitRun(runID)
	if r := got["run"].(map[string]any); r["status"] != "AUTOMATION_RUN_STATUS_SUCCEEDED" {
		t.Fatalf("run = %v", r)
	}
	steps, _ := got["steps"].([]any)
	if len(steps) != 1 || steps[0].(map[string]any)["step_name"] != "ask" {
		t.Fatalf("steps = %v", got["steps"])
	}
	// The service (what the Dashboard reads) holds the very same run.
	if stored, err := runRepo.Get(ctx, "ws-a", runID); err != nil || stored.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED {
		t.Fatalf("service run = %v, err %v", stored, err)
	}
	listed := call(reader, "list_automation_runs", map[string]any{"automation_name": "nightly"}, false)
	runs, _ := listed["runs"].([]any)
	if len(runs) != 1 || runs[0].(map[string]any)["id"] != runID {
		t.Fatalf("list_automation_runs = %v", listed)
	}

	// Webhook step I/O and the webhook delivery URL never leave the server.
	hookRun := call(editor, "run_automation", map[string]any{"name": "hook"}, false)["run"].(map[string]any)["id"].(string)
	waitRun(hookRun)
	call(reader, "list_automation_runs", map[string]any{}, false)
	call(reader, "get_automation", map[string]any{"name": "hook"}, false)
}
