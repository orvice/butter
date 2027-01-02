package http

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/quota"
	"go.orx.me/apps/butter/internal/runtime/runner"
	wsctx "go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// a2aRunner is the slice of runner.Service the A2A handler uses; it lets tests
// observe which agent and workspace a task is dispatched with.
type a2aRunner interface {
	Run(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo, onEvent runner.EventCallback, onCompaction runner.CompactionCallback) (string, error)
}

// A2AHandler serves the A2A protocol endpoints for enabled agents.
type A2AHandler struct {
	cfg *config.AppConfig // read agents at request time (populated by Butterfly after init)

	mu        sync.RWMutex
	runnerSvc a2aRunner
}

// NewA2AHandler creates an A2A handler. The runner service must be set
// via SetRunnerService before requests can be processed.
func NewA2AHandler(cfg *config.AppConfig) *A2AHandler {
	return &A2AHandler{cfg: cfg}
}

// SetRunnerService sets the runner service after bootstrap completes.
func (h *A2AHandler) SetRunnerService(svc a2aRunner) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.runnerSvc = svc
}

func (h *A2AHandler) getRunner() a2aRunner {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.runnerSvc
}

// Register registers A2A routes on the Gin engine. The path segment is the
// agent's immutable agent_id; the legacy agent name keeps working for agents
// that have not been assigned an ID yet.
func (h *A2AHandler) Register(r *gin.Engine) {
	r.GET("/a2a/:agent_ref/.well-known/agent.json", h.AgentCard)
	r.POST("/a2a/:agent_ref", h.TaskSend)
}

// errWorkspaceRequired is returned when the authenticated caller carries no
// workspace (no X-Workspace-ID for a session/root token, or an unauthenticated
// dev setup). A2A never guesses a workspace: it would otherwise have to scan
// every workspace's agents.
const errWorkspaceRequired = "workspace required (set X-Workspace-ID header)"

// a2aCodeQuotaExceeded answers a task that a limit refused (ADR-0024). It is in
// the range that JSON-RPC leaves to servers, apart from the codes that A2A
// defines itself, which begin at -32001.
const a2aCodeQuotaExceeded = -32029

// findA2AAgent returns the agent proto config addressed by its immutable
// agent_id inside the caller's workspace, if it exists and has enable_a2a set.
// agent_id is unique only within one workspace (ADR-0010), so the lookup is
// scoped to workspaceID; an agent in another workspace is indistinguishable
// from a missing one.
func (h *A2AHandler) findA2AAgent(workspaceID, agentID string) *agentsv1.Agent {
	if workspaceID == "" || agentID == "" {
		return nil
	}
	for i := range h.cfg.Agents {
		ag := &h.cfg.Agents[i]
		if ag.GetWorkspaceId() == workspaceID && ag.GetAgentId() == agentID && ag.GetEnableA2A() {
			return ag
		}
	}
	return nil
}

// callerWorkspace returns the workspace the auth middleware resolved for the
// request (X-Workspace-ID after the membership check, or the API token's own
// workspace).
func callerWorkspace(c *gin.Context) (string, bool) {
	return wsctx.FromContext(c.Request.Context())
}

// AgentCard serves the A2A agent card for a specific agent.
func (h *A2AHandler) AgentCard(c *gin.Context) {
	workspaceID, ok := callerWorkspace(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": errWorkspaceRequired})
		return
	}
	ag := h.findA2AAgent(workspaceID, c.Param("agent_ref"))
	if ag == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "agent not found"})
		return
	}

	card := buildAgentCard(ag)
	c.JSON(http.StatusOK, card)
}

// TaskSend handles A2A tasks/send JSON-RPC requests.
func (h *A2AHandler) TaskSend(c *gin.Context) {
	workspaceID, ok := callerWorkspace(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": errWorkspaceRequired})
		return
	}
	ag := h.findA2AAgent(workspaceID, c.Param("agent_ref"))
	if ag == nil {
		c.JSON(http.StatusOK, jsonRPCError(nil, -32001, "agent not found"))
		return
	}
	agentName := ag.GetName()

	svc := h.getRunner()
	if svc == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "service not ready"})
		return
	}

	var req JSONRPCRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, jsonRPCError(req.ID, -32700, "parse error"))
		return
	}

	if req.Method != "tasks/send" {
		c.JSON(http.StatusOK, jsonRPCError(req.ID, -32601, "method not found"))
		return
	}

	// Extract input text from A2A message params.
	input := extractInputText(&req.Params)
	if input == "" {
		c.JSON(http.StatusOK, jsonRPCError(req.ID, -32602, "empty input"))
		return
	}

	// Use task ID as session ID, or generate one.
	sessionID := req.Params.ID
	if sessionID == "" {
		sessionID = uuid.New().String()
	}

	ctxInfo := &agentsv1.ContextInfo{
		Uuid:      uuid.Must(uuid.NewV7()).String(),
		SessionId: sessionID,
		UserId:    "a2a",
		// The caller picks the session ID, so what groups the sessions has to
		// tell the workspaces apart: both may have an agent of this name.
		ChannelName: "a2a:" + workspaceID + ":" + agentName,
		Source:      agentsv1.ContextSource_CONTEXT_SOURCE_A2A,
		ChatType:    agentsv1.ChatType_CHAT_TYPE_PRIVATE,
		// The caller's workspace, not the agent's: the runner enforces the
		// tenant boundary against it as a second line of defense.
		WorkspaceId: workspaceID,
		Metadata: map[string]string{
			"task_id": sessionID,
		},
	}

	parts := []*genai.Part{genai.NewPartFromText(input)}
	result, err := svc.Run(c.Request.Context(), agentName, parts, "", ctxInfo, nil, nil)
	if exceeded, ok := errors.AsType[*quota.ExceededError](err); ok {
		c.JSON(http.StatusOK, jsonRPCError(req.ID, a2aCodeQuotaExceeded, exceeded.Error()))
		return
	}
	if err != nil {
		c.JSON(http.StatusOK, jsonRPCError(req.ID, -32000, err.Error()))
		return
	}

	c.JSON(http.StatusOK, jsonRPCResult(req.ID, sessionID, result))
}

// --- A2A protocol types ---

// JSONRPCRequest represents an A2A JSON-RPC 2.0 request.
type JSONRPCRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id,omitempty"`
	Method  string         `json:"method"`
	Params  TaskSendParams `json:"params"`
}

// TaskSendParams contains the params for a tasks/send request.
type TaskSendParams struct {
	ID      string  `json:"id,omitempty"`
	Message Message `json:"message"`
}

// Message represents an A2A message with role and parts.
type Message struct {
	Role  string        `json:"role"`
	Parts []MessagePart `json:"parts"`
}

// MessagePart represents a part of an A2A message.
type MessagePart struct {
	Type string `json:"type,omitempty"`
	Text string `json:"text,omitempty"`
}

// AgentCard represents an A2A agent card.
type AgentCard struct {
	Name         string       `json:"name"`
	Description  string       `json:"description,omitempty"`
	URL          string       `json:"url"`
	Version      string       `json:"version"`
	Capabilities Capabilities `json:"capabilities"`
}

// Capabilities describes what the agent supports.
type Capabilities struct {
	Streaming bool `json:"streaming"`
}

func buildAgentCard(ag *agentsv1.Agent) AgentCard {
	return AgentCard{
		Name:        ag.GetName(),
		Description: ag.GetDescription(),
		URL:         "/a2a/" + ag.GetAgentId(),
		Version:     "0.1.0",
		Capabilities: Capabilities{
			Streaming: false,
		},
	}
}

func extractInputText(params *TaskSendParams) string {
	for _, part := range params.Message.Parts {
		if part.Text != "" {
			return part.Text
		}
	}
	return ""
}

// --- JSON-RPC response helpers ---

type jsonRPCResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id,omitempty"`
	Result  any    `json:"result,omitempty"`
	Error   any    `json:"error,omitempty"`
}

type jsonRPCErrorObj struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type taskResult struct {
	ID     string  `json:"id"`
	Status status  `json:"status"`
	Output Message `json:"output,omitempty"`
}

type status struct {
	State string `json:"state"`
}

func jsonRPCError(id any, code int, message string) jsonRPCResponse {
	return jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   jsonRPCErrorObj{Code: code, Message: message},
	}
}

func jsonRPCResult(id any, taskID, text string) jsonRPCResponse {
	return jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: taskResult{
			ID:     taskID,
			Status: status{State: "completed"},
			Output: Message{
				Role: "agent",
				Parts: []MessagePart{
					{Type: "text", Text: text},
				},
			},
		},
	}
}
