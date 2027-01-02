package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"go.orx.me/apps/butter/internal/repo/auth"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// agentService is the slice of AgentService the Workspace MCP uses, so that an
// agent is shown with the content that is in effect, and a change is validated,
// reloaded and rolled back as one made in the Dashboard.
type agentService interface {
	GetAgent(context.Context, *connect.Request[agentsv1.GetAgentRequest]) (*connect.Response[agentsv1.GetAgentResponse], error)
	UpdateAgentIfVersion(context.Context, *agentsv1.Agent, int64) (*agentsv1.Agent, error)
}

// agentFields and agentConfigFields are what update_agent can change, each with
// the JSON schema of its value. Left out on purpose:
//   - config.mcp_servers and metadata, which can hold credentials and are
//     redacted when read, so that what was read cannot be written back;
//   - enable_a2a, enable_openai_api and enable_agui, which open the agent to
//     callers outside the Dashboard;
//   - type and everything the server controls.
var (
	agentFields = map[string]string{
		"display_name":    `{"type": "string"}`,
		"description":     `{"type": "string", "description": "Tells other agents when to delegate to this one"}`,
		"labels":          `{"type": ["object", "null"], "additionalProperties": {"type": "string"}, "description": "Replacement labels, or null to clear"}`,
		"child_agent_ids": `{"type": "array", "items": {"type": "string"}, "description": "Full ordered list of child agent IDs"}`,
	}
	agentConfigFields = map[string]string{
		"model":                       `{"type": "string", "description": "Model name or alias, or group:<group_id>"}`,
		"instruction":                 `{"type": "string", "description": "Full replacement instruction"}`,
		"global_instruction":          `{"type": "string", "description": "Full replacement instruction for the whole agent tree"}`,
		"mcp_server_ids":              `{"type": "array", "items": {"type": "string"}, "description": "Full list of MCP server IDs, from list_mcp_servers"}`,
		"remote_agent_ids":            `{"type": "array", "items": {"type": "string"}, "description": "Full list of remote agent IDs"}`,
		"skills":                      `{"type": "array", "items": {"type": "string"}, "description": "Full list of skill names"}`,
		"file_mounts":                 `{"type": "array", "items": {"type": "object"}, "description": "Full list of file space mounts"}`,
		"runtime":                     `{"type": ["object", "null"]}`,
		"context_guard":               `{"type": ["object", "null"]}`,
		"memory":                      `{"type": ["object", "null"]}`,
		"result_cards":                `{"type": ["object", "null"]}`,
		"mcp_code_mode":               `{"type": "boolean"}`,
		"mcp_tool_search":             `{"type": "boolean"}`,
		"disallow_transfer_to_parent": `{"type": "boolean"}`,
		"disallow_transfer_to_peers":  `{"type": "boolean"}`,
		"include_contents":            `{"type": "string", "enum": ["LLM_INCLUDE_CONTENTS_UNSPECIFIED", "LLM_INCLUDE_CONTENTS_DEFAULT", "LLM_INCLUDE_CONTENTS_NONE"]}`,
		"output_key":                  `{"type": "string"}`,
		"input_schema_json":           `{"type": "string", "description": "JSON schema as text, or empty to clear"}`,
		"output_schema_json":          `{"type": "string", "description": "JSON schema as text, or empty to clear"}`,
		"max_iterations":              `{"type": "integer", "minimum": 0, "description": "Loop agents only; 0 is no limit"}`,
		"workflow":                    `{"type": "object", "description": "Full replacement graph of a workflow agent: nodes and edges"}`,
		"pi":                          `{"type": "object", "description": "Full replacement binding of a PI agent"}`,
		"cursor":                      `{"type": "object", "description": "Full replacement binding of a CURSOR agent"}`,
	}
)

var agentUpdateSchema = json.RawMessage(fmt.Sprintf(`{
  "type": "object",
  "required": ["agent_id", "expected_version", "changes"],
  "additionalProperties": false,
  "properties": {
    "agent_id": {"type": "string", "minLength": 1, "description": "The immutable agent_id of an existing agent"},
    "expected_version": {"type": "string", "minLength": 1, "description": "Version from get_agent"},
    "changes": {
      "type": "object",
      "minProperties": 1,
      "additionalProperties": false,
      "properties": {
        "config": {"type": "object", "minProperties": 1, "additionalProperties": false, "properties": {%s}},
        %s
      }
    }
  }
}`, schemaProperties(agentConfigFields), schemaProperties(agentFields)))

func schemaProperties(fields map[string]string) string {
	properties := make([]string, 0, len(fields))
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		properties = append(properties, fmt.Sprintf("%q: %s", name, fields[name]))
	}
	return strings.Join(properties, ",\n")
}

func (s *Service) SetAgentService(service agentService) {
	s.agents = service
}

func (s *Service) registerAgentEditTools(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "update_agent",
		Description: "Apply specified changes to an existing agent; they take effect from its next turn. Read it first with get_agent. Use the returned version as expected_version and reuse the field shapes from the agent. Each named field replaces that field as a whole, and fields that are not named, in config too, are kept. Inline MCP servers, metadata and the protocols an agent is exposed through are configured in the Dashboard.",
		InputSchema: agentUpdateSchema,
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true},
	}, s.updateAgent)
}

type getAgentInput struct {
	AgentID string `json:"agent_id" jsonschema:"the immutable agent_id"`
}

type agentOutput struct {
	Agent   map[string]any `json:"agent"`
	Version string         `json:"version"`
}

func visibleAgent(agent *agentsv1.Agent) agentOutput {
	return agentOutput{Agent: protoToMap(redactAgent(agent)), Version: strconv.FormatInt(agent.GetVersion(), 10)}
}

func (s *Service) getAgent(ctx context.Context, _ *mcp.CallToolRequest, in getAgentInput) (*mcp.CallToolResult, agentOutput, error) {
	agent, err := s.loadAgent(ctx, in.AgentID)
	if err != nil {
		return nil, agentOutput{}, err
	}
	return nil, visibleAgent(agent), nil
}

func (s *Service) loadAgent(ctx context.Context, agentID string) (*agentsv1.Agent, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, errors.New("agent_id is required")
	}
	if s.agents == nil {
		return nil, errors.New("agent service not available")
	}
	res, err := s.agents.GetAgent(ctx, connect.NewRequest(&agentsv1.GetAgentRequest{AgentId: agentID}))
	if err != nil {
		return nil, agentToolError(err, "agent service unavailable")
	}
	return res.Msg.GetAgent(), nil
}

type updateAgentInput struct {
	AgentID         string                     `json:"agent_id"`
	ExpectedVersion string                     `json:"expected_version"`
	Changes         map[string]json.RawMessage `json:"changes"`
}

func (s *Service) updateAgent(ctx context.Context, _ *mcp.CallToolRequest, in updateAgentInput) (*mcp.CallToolResult, agentOutput, error) {
	if !auth.IsMCPAgentEditor(ctx) {
		return nil, agentOutput{}, errors.New("an MCP agent editor token is required")
	}
	version, err := strconv.ParseInt(in.ExpectedVersion, 10, 64)
	if err != nil {
		return nil, agentOutput{}, errors.New("expected_version must be the version from get_agent")
	}
	agent, err := s.loadAgent(ctx, in.AgentID)
	if err != nil {
		return nil, agentOutput{}, err
	}
	// The changes are applied to what is stored now, which has to be what the
	// caller read. The service compares again when it writes.
	if agent.GetVersion() != version {
		return nil, agentOutput{}, errAgentChanged
	}
	if err := applyAgentChanges(agent, in.Changes); err != nil {
		return nil, agentOutput{}, err
	}
	updated, err := s.agents.UpdateAgentIfVersion(ctx, agent, version)
	if err != nil {
		return nil, agentOutput{}, agentToolError(err,
			"the change was not applied: the agent could not be saved or rebuilt with it; check that the models, MCP servers, skills and agents it names exist in this workspace")
	}
	tokenID, _ := auth.APITokenFromContext(ctx)
	log.FromContext(ctx).Info("agent updated through workspace MCP",
		"workspace_id", updated.GetWorkspaceId(), "agent_id", updated.GetAgentId(), "version", updated.GetVersion(), "token_id", tokenID)
	return nil, visibleAgent(updated), nil
}

func applyAgentChanges(agent *agentsv1.Agent, changes map[string]json.RawMessage) error {
	changes = maps.Clone(changes)
	rawConfig, hasConfig := changes["config"]
	delete(changes, "config")
	if !hasConfig && len(changes) == 0 {
		return errors.New("changes must name at least one field")
	}
	if err := replaceFields(agent, "", changes, agentFields); err != nil {
		return err
	}
	if !hasConfig {
		return nil
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(rawConfig, &config); err != nil || len(config) == 0 {
		return errors.New("config must be an object that names at least one field")
	}
	if agent.Config == nil {
		agent.Config = &agentsv1.AgentConfig{}
	}
	return replaceFields(agent.Config, "config.", config, agentConfigFields)
}

// replaceFields sets each field of msg that changes names to its value there,
// and clears it if that is null or the default. Only allowed fields may change.
func replaceFields(msg proto.Message, path string, changes map[string]json.RawMessage, allowed map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		if _, ok := allowed[name]; !ok {
			return fmt.Errorf("%s%s cannot be changed through MCP", path, name)
		}
	}
	raw, err := json.Marshal(changes)
	if err != nil {
		return errors.New("invalid agent changes")
	}
	dst := msg.ProtoReflect()
	patch := dst.New()
	if err := protojson.Unmarshal(raw, patch.Interface()); err != nil {
		return fmt.Errorf("invalid agent changes: %w", err)
	}
	for name := range changes {
		field := dst.Descriptor().Fields().ByName(protoreflect.Name(name))
		if patch.Has(field) {
			dst.Set(field, patch.Get(field))
		} else {
			dst.Clear(field)
		}
	}
	return nil
}

var errAgentChanged = errors.New("agent changed; call get_agent and retry")

// agentToolError returns what a caller can act on. Anything else can be about
// the server's own parts, so it becomes the given text; AgentService logs it.
func agentToolError(err error, other string) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		switch connectErr.Code() {
		case connect.CodeAborted:
			return errAgentChanged
		case connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodeFailedPrecondition:
			return errors.New(connectErr.Message())
		}
	}
	return errors.New(other)
}
