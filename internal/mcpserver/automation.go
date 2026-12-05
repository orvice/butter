package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/auth"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type automationService interface {
	ListAutomations(context.Context, *connect.Request[agentsv1.ListAutomationsRequest]) (*connect.Response[agentsv1.ListAutomationsResponse], error)
	GetVersionedAutomation(context.Context, string) (*agentsv1.Automation, string, error)
	UpdateAutomationIfVersion(context.Context, *agentsv1.Automation, string) (string, error)
}

func (s *Service) registerAutomationTools(server *mcp.Server, editor bool) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_automations",
		Description: "List existing automation definitions in the current workspace.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, s.listAutomations)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_automation",
		Description: "Read one automation definition and its version. Webhook connection details are omitted.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, s.getAutomation)
	if editor {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "update_automation",
			Description: "Apply specified changes to an existing automation. Read it first with get_automation. Use the returned version as expected_version and reuse the field shapes from the definition.",
			InputSchema: json.RawMessage(automationUpdateSchema),
			Annotations: &mcp.ToolAnnotations{IdempotentHint: true},
		}, s.updateAutomation)
	}
}

type listAutomationsInput struct{}

type automationSummary struct {
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	TriggerType string `json:"trigger_type"`
}

type listAutomationsOutput struct {
	Automations []automationSummary `json:"automations"`
}

func (s *Service) listAutomations(ctx context.Context, _ *mcp.CallToolRequest, _ listAutomationsInput) (*mcp.CallToolResult, listAutomationsOutput, error) {
	res, err := s.automations.ListAutomations(ctx, connect.NewRequest(&agentsv1.ListAutomationsRequest{}))
	if err != nil {
		return nil, listAutomationsOutput{}, automationToolError(err)
	}
	out := listAutomationsOutput{Automations: make([]automationSummary, 0, len(res.Msg.GetAutomations()))}
	for _, a := range res.Msg.GetAutomations() {
		out.Automations = append(out.Automations, automationSummary{
			Name: a.GetName(), Enabled: a.GetEnabled(), TriggerType: a.GetTrigger().GetType().String(),
		})
	}
	return nil, out, nil
}

type getAutomationInput struct {
	Name string `json:"name" jsonschema:"the automation name"`
}

type automationOutput struct {
	Automation map[string]any `json:"automation"`
	Version    string         `json:"version"`
}

func (s *Service) getAutomation(ctx context.Context, _ *mcp.CallToolRequest, in getAutomationInput) (*mcp.CallToolResult, automationOutput, error) {
	if strings.TrimSpace(in.Name) == "" {
		return nil, automationOutput{}, errors.New("name is required")
	}
	a, version, err := s.automations.GetVersionedAutomation(ctx, strings.TrimSpace(in.Name))
	if err != nil {
		return nil, automationOutput{}, automationToolError(err)
	}
	return nil, visibleAutomation(a, version), nil
}

const automationUpdateSchema = `{
  "type": "object",
  "required": ["name", "expected_version", "changes"],
  "additionalProperties": false,
  "properties": {
    "name": {"type": "string", "minLength": 1, "description": "Name of the existing automation"},
    "expected_version": {"type": "string", "minLength": 1, "description": "Version from get_automation"},
    "changes": {
      "type": "object",
      "minProperties": 1,
      "additionalProperties": false,
      "properties": {
        "enabled": {"type": "boolean"},
        "trigger": {"type": "object", "description": "Replacement trigger. For a schedule, use type AUTOMATION_TRIGGER_TYPE_SCHEDULE with schedule.schedule (cron expression) and optional schedule.timezone (IANA name)."},
        "conditions": {"type": "array", "items": {"type": "object"}, "description": "Replacement conditions, or [] to clear"},
        "steps": {"type": "array", "items": {"type": "object"}, "description": "Full ordered step list. Agent steps use type AUTOMATION_STEP_TYPE_INVOKE_AGENT and invoke_agent.agent_id with optional invoke_agent.input. Keep each existing webhook step by name and type, with optional policy."},
        "policy": {"type": ["object", "null"], "description": "Replacement execution policy, or null to clear"}
      }
    }
  }
}`

type updateAutomationInput struct {
	Name            string                     `json:"name"`
	ExpectedVersion string                     `json:"expected_version"`
	Changes         map[string]json.RawMessage `json:"changes"`
}

func (s *Service) updateAutomation(ctx context.Context, _ *mcp.CallToolRequest, in updateAutomationInput) (*mcp.CallToolResult, automationOutput, error) {
	if !auth.IsMCPAutomationEditor(ctx) {
		return nil, automationOutput{}, errors.New("an MCP automation editor token is required")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, automationOutput{}, errors.New("name is required")
	}
	a, version, err := s.automations.GetVersionedAutomation(ctx, name)
	if err != nil {
		return nil, automationOutput{}, automationToolError(err)
	}
	if in.ExpectedVersion != version {
		return nil, automationOutput{}, errors.New("automation changed; call get_automation and retry")
	}
	if err := applyAutomationChanges(a, in.Changes); err != nil {
		return nil, automationOutput{}, err
	}
	version, err = s.automations.UpdateAutomationIfVersion(ctx, a, version)
	if err != nil {
		return nil, automationOutput{}, automationToolError(err)
	}
	tokenID, _ := auth.APITokenFromContext(ctx)
	log.FromContext(ctx).Info("automation updated through workspace MCP",
		"workspace_id", a.GetWorkspaceId(), "automation", a.GetName(), "token_id", tokenID)
	return nil, visibleAutomation(a, version), nil
}

func applyAutomationChanges(a *agentsv1.Automation, changes map[string]json.RawMessage) error {
	raw, err := json.Marshal(changes)
	if err != nil {
		return errors.New("invalid automation changes")
	}
	patch := &agentsv1.Automation{}
	if err := protojson.Unmarshal(raw, patch); err != nil {
		return fmt.Errorf("invalid automation changes: %w", err)
	}
	if _, ok := changes["enabled"]; ok {
		a.Enabled = patch.GetEnabled()
	}
	if _, ok := changes["trigger"]; ok {
		if err := applyAutomationTrigger(a, patch.GetTrigger()); err != nil {
			return err
		}
	}
	if _, ok := changes["conditions"]; ok {
		a.Conditions = patch.GetConditions()
	}
	if _, ok := changes["steps"]; ok {
		if err := applyAutomationSteps(a, patch.GetSteps()); err != nil {
			return err
		}
	}
	if _, ok := changes["policy"]; ok {
		a.Policy = patch.GetPolicy()
	}
	return nil
}

func applyAutomationTrigger(a *agentsv1.Automation, next *agentsv1.AutomationTrigger) error {
	current := a.GetTrigger()
	const webhook = agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_WEBHOOK
	if next.GetWebhook() != nil {
		return errors.New("configure webhook triggers in the Dashboard")
	}
	if current.GetType() == webhook || next.GetType() == webhook {
		if current.GetType() != webhook || !proto.Equal(next, &agentsv1.AutomationTrigger{Type: webhook}) {
			return errors.New("configure webhook triggers in the Dashboard")
		}
		return nil
	}
	if next != nil {
		next.Webhook = current.GetWebhook()
	}
	a.Trigger = next
	return nil
}

func applyAutomationSteps(a *agentsv1.Automation, next []*agentsv1.AutomationStep) error {
	webhooks := make(map[string]*agentsv1.AutomationStep)
	for _, step := range a.GetSteps() {
		if isWebhookStep(step) {
			webhooks[step.GetName()] = step
		}
	}
	for i, step := range next {
		current := webhooks[step.GetName()]
		if current == nil && !isWebhookStep(step) {
			continue
		}
		if current == nil || !proto.Equal(step, webhookStepSummary(step)) || step.GetType() != current.GetType() {
			return errors.New("configure webhook steps in the Dashboard")
		}
		step = proto.Clone(current).(*agentsv1.AutomationStep)
		step.Policy = next[i].GetPolicy()
		next[i] = step
		delete(webhooks, step.GetName())
	}
	if len(webhooks) != 0 {
		return errors.New("remove webhook steps in the Dashboard")
	}
	a.Steps = next
	return nil
}

func isWebhookStep(step *agentsv1.AutomationStep) bool {
	return step.GetType() == agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK || step.GetCallWebhook() != nil
}

func webhookStepSummary(step *agentsv1.AutomationStep) *agentsv1.AutomationStep {
	return &agentsv1.AutomationStep{Name: step.GetName(), Type: step.GetType(), Policy: step.GetPolicy()}
}

func visibleAutomation(a *agentsv1.Automation, version string) automationOutput {
	visible := proto.Clone(a).(*agentsv1.Automation)
	// Metadata can hold integration credentials and is outside the edit surface.
	visible.Metadata = nil
	if trigger := visible.GetTrigger(); trigger != nil {
		trigger.Webhook = nil
		if trigger.GetType() == agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_WEBHOOK {
			visible.Trigger = &agentsv1.AutomationTrigger{Type: trigger.GetType()}
		}
	}
	for i, step := range visible.GetSteps() {
		if isWebhookStep(step) {
			visible.Steps[i] = webhookStepSummary(step)
		}
	}
	out := protoToMap(visible)
	out["enabled"] = visible.GetEnabled()
	return automationOutput{Automation: out, Version: version}
}

func automationToolError(err error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		switch connectErr.Code() {
		case connect.CodeAborted:
			return errors.New("automation changed; call get_automation and retry")
		case connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodeFailedPrecondition:
			return errors.New(connectErr.Message())
		}
	}
	return errors.New("automation service unavailable")
}
