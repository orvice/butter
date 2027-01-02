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

// automationService is the slice of AutomationService the Workspace MCP uses.
// Every write goes through it, so an edit made by an agent passes the same
// workspace scoping, definition validation and scheduling as one made from the
// Dashboard.
type automationService interface {
	ListAutomations(context.Context, *connect.Request[agentsv1.ListAutomationsRequest]) (*connect.Response[agentsv1.ListAutomationsResponse], error)
	GetVersionedAutomation(context.Context, string) (*agentsv1.Automation, string, error)
	UpdateAutomationIfVersion(context.Context, *agentsv1.Automation, string) (string, error)
	CreateValidatedAutomation(context.Context, *agentsv1.Automation) (*agentsv1.Automation, error)
	RunAutomationNow(context.Context, *connect.Request[agentsv1.RunAutomationNowRequest]) (*connect.Response[agentsv1.RunAutomationNowResponse], error)
	ListAutomationRuns(context.Context, *connect.Request[agentsv1.ListAutomationRunsRequest]) (*connect.Response[agentsv1.ListAutomationRunsResponse], error)
	GetAutomationRun(context.Context, *connect.Request[agentsv1.GetAutomationRunRequest]) (*connect.Response[agentsv1.GetAutomationRunResponse], error)
	ListAutomationStepRuns(context.Context, *connect.Request[agentsv1.ListAutomationStepRunsRequest]) (*connect.Response[agentsv1.ListAutomationStepRunsResponse], error)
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
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_automation_runs",
		Description: "List runs of the current workspace's automations, newest first, optionally for one automation. Use the run id with get_automation_run.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, s.listAutomationRuns)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_automation_run",
		Description: "Read one automation run and the status of each of its steps. The run id is the same one the Dashboard and mobile app show.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, s.getAutomationRun)
	if editor {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "create_automation",
			Description: "Create an automation in the current workspace. Use a MANUAL or SCHEDULE trigger (schedule.schedule is a cron expression, schedule.timezone an IANA name) and agent steps (type AUTOMATION_STEP_TYPE_INVOKE_AGENT with invoke_agent.agent_id and optional invoke_agent.input). Webhook triggers, steps and delivery are configured in the Dashboard.",
			InputSchema: json.RawMessage(automationCreateSchema),
		}, s.createAutomation)
		mcp.AddTool(server, &mcp.Tool{
			Name:        "run_automation",
			Description: "Start an automation now, regardless of its trigger. Returns the run; follow it with get_automation_run.",
			InputSchema: json.RawMessage(automationRunSchema),
		}, s.runAutomation)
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
        "policy": {"type": ["object", "null"], "description": "Replacement execution policy, or null to clear"},
        "delivery": {"type": ["object", "null"], "description": "Replacement result delivery: type AUTOMATION_DELIVERY_TYPE_LOG, _NOTIFY_GROUP (notify_group_name) or _TELEGRAM_DESTINATION (telegram_destination_id), or null to clear. Webhook delivery is configured in the Dashboard."},
        "notify_on": {"type": "string", "enum": ["AUTOMATION_NOTIFY_ON_ALWAYS", "AUTOMATION_NOTIFY_ON_FAILURE", "AUTOMATION_NOTIFY_ON_SUCCESS"], "description": "Which run outcomes are delivered"}
      }
    }
  }
}`

const automationCreateSchema = `{
  "type": "object",
  "required": ["name", "trigger", "steps"],
  "additionalProperties": false,
  "properties": {
    "name": {"type": "string", "minLength": 1, "description": "Unique automation name in the workspace"},
    "enabled": {"type": "boolean", "description": "Defaults to true"},
    "trigger": {"type": "object", "description": "type AUTOMATION_TRIGGER_TYPE_MANUAL, or AUTOMATION_TRIGGER_TYPE_SCHEDULE with schedule.schedule (cron expression) and optional schedule.timezone (IANA name)."},
    "conditions": {"type": "array", "items": {"type": "object"}},
    "steps": {"type": "array", "minItems": 1, "items": {"type": "object"}, "description": "Ordered agent steps: type AUTOMATION_STEP_TYPE_INVOKE_AGENT, invoke_agent.agent_id, optional invoke_agent.input."},
    "policy": {"type": "object"},
    "delivery": {"type": "object", "description": "type AUTOMATION_DELIVERY_TYPE_LOG, _NOTIFY_GROUP (notify_group_name) or _TELEGRAM_DESTINATION (telegram_destination_id)."},
    "notify_on": {"type": "string", "enum": ["AUTOMATION_NOTIFY_ON_ALWAYS", "AUTOMATION_NOTIFY_ON_FAILURE", "AUTOMATION_NOTIFY_ON_SUCCESS"]}
  }
}`

const automationRunSchema = `{
  "type": "object",
  "required": ["name"],
  "additionalProperties": false,
  "properties": {
    "name": {"type": "string", "minLength": 1, "description": "Name of the automation to run"},
    "trigger_payload_json": {"type": "string", "description": "Optional JSON object made available to the run's conditions and templates"}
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
	if _, ok := changes["delivery"]; ok {
		if err := applyAutomationDelivery(a, patch.GetDelivery()); err != nil {
			return err
		}
	}
	if _, ok := changes["notify_on"]; ok {
		a.NotifyOn = patch.GetNotifyOn()
	}
	return nil
}

const errWebhookDelivery = "configure webhook delivery in the Dashboard"

// applyAutomationDelivery replaces the delivery target. A webhook URL can be a
// credential, so MCP can neither set one nor remove or replace an existing
// webhook target; it keeps it as is.
func applyAutomationDelivery(a *agentsv1.Automation, next *agentsv1.AutomationDelivery) error {
	const webhook = agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_WEBHOOK
	current := a.GetDelivery()
	if next.GetWebhookUrl() != "" {
		return errors.New(errWebhookDelivery)
	}
	if current.GetType() == webhook || next.GetType() == webhook {
		if current.GetType() != webhook || next.GetType() != webhook {
			return errors.New(errWebhookDelivery)
		}
		return nil
	}
	a.Delivery = next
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
	if delivery := visible.GetDelivery(); delivery != nil {
		delivery.WebhookUrl = ""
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
		case connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodeFailedPrecondition, connect.CodeAlreadyExists, connect.CodeResourceExhausted:
			return errors.New(connectErr.Message())
		}
	}
	return errors.New("automation service unavailable")
}

type createAutomationInput map[string]json.RawMessage

// automationCreateFields are the fields create_automation accepts.
var automationCreateFields = map[string]struct{}{
	"name": {}, "enabled": {}, "trigger": {}, "conditions": {}, "steps": {}, "policy": {}, "delivery": {}, "notify_on": {},
}

func (s *Service) createAutomation(ctx context.Context, _ *mcp.CallToolRequest, in createAutomationInput) (*mcp.CallToolResult, automationOutput, error) {
	if !auth.IsMCPAutomationEditor(ctx) {
		return nil, automationOutput{}, errors.New("an MCP automation editor token is required")
	}
	for key := range in {
		if _, ok := automationCreateFields[key]; !ok {
			return nil, automationOutput{}, fmt.Errorf("unsupported field %q", key)
		}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, automationOutput{}, errors.New("invalid automation")
	}
	a := &agentsv1.Automation{}
	if err := protojson.Unmarshal(raw, a); err != nil {
		return nil, automationOutput{}, fmt.Errorf("invalid automation: %w", err)
	}
	if _, ok := in["enabled"]; !ok {
		a.Enabled = true
	}
	// Webhook URLs, headers and payloads can be credentials; they are entered
	// in the Dashboard, never through an agent.
	if a.GetTrigger().GetType() == agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_WEBHOOK || a.GetTrigger().GetWebhook() != nil {
		return nil, automationOutput{}, errors.New("configure webhook triggers in the Dashboard")
	}
	for _, step := range a.GetSteps() {
		if isWebhookStep(step) {
			return nil, automationOutput{}, errors.New("configure webhook steps in the Dashboard")
		}
	}
	if a.GetDelivery().GetType() == agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_WEBHOOK || a.GetDelivery().GetWebhookUrl() != "" {
		return nil, automationOutput{}, errors.New(errWebhookDelivery)
	}
	created, err := s.automations.CreateValidatedAutomation(ctx, a)
	if err != nil {
		return nil, automationOutput{}, automationToolError(err)
	}
	tokenID, _ := auth.APITokenFromContext(ctx)
	log.FromContext(ctx).Info("automation created through workspace MCP",
		"workspace_id", created.GetWorkspaceId(), "automation", created.GetName(), "token_id", tokenID)
	return nil, visibleAutomation(created, created.GetVersion()), nil
}

type runAutomationInput struct {
	Name               string `json:"name"`
	TriggerPayloadJSON string `json:"trigger_payload_json,omitempty"`
}

type automationRunOutput struct {
	Run map[string]any `json:"run"`
}

func (s *Service) runAutomation(ctx context.Context, _ *mcp.CallToolRequest, in runAutomationInput) (*mcp.CallToolResult, automationRunOutput, error) {
	if !auth.IsMCPAutomationEditor(ctx) {
		return nil, automationRunOutput{}, errors.New("an MCP automation editor token is required")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, automationRunOutput{}, errors.New("name is required")
	}
	res, err := s.automations.RunAutomationNow(ctx, connect.NewRequest(&agentsv1.RunAutomationNowRequest{
		Name: name, TriggerPayloadJson: in.TriggerPayloadJSON,
	}))
	if err != nil {
		return nil, automationRunOutput{}, automationToolError(err)
	}
	tokenID, _ := auth.APITokenFromContext(ctx)
	log.FromContext(ctx).Info("automation run started through workspace MCP",
		"workspace_id", res.Msg.GetRun().GetWorkspaceId(), "automation", name, "run_id", res.Msg.GetRun().GetId(), "token_id", tokenID)
	return nil, automationRunOutput{Run: protoToMap(visibleRun(res.Msg.GetRun()))}, nil
}

type listAutomationRunsInput struct {
	AutomationName string `json:"automation_name,omitempty" jsonschema:"optional automation name; empty lists runs of every automation"`
	Limit          int32  `json:"limit,omitempty" jsonschema:"maximum runs to return (default 20, max 200)"`
	PageToken      string `json:"page_token,omitempty" jsonschema:"next_page_token from a previous call"`
}

type listAutomationRunsOutput struct {
	Runs          []map[string]any `json:"runs"`
	NextPageToken string           `json:"next_page_token,omitempty"`
}

func (s *Service) listAutomationRuns(ctx context.Context, _ *mcp.CallToolRequest, in listAutomationRunsInput) (*mcp.CallToolResult, listAutomationRunsOutput, error) {
	res, err := s.automations.ListAutomationRuns(ctx, connect.NewRequest(&agentsv1.ListAutomationRunsRequest{
		AutomationName: strings.TrimSpace(in.AutomationName), PageSize: in.Limit, PageToken: in.PageToken,
	}))
	if err != nil {
		return nil, listAutomationRunsOutput{}, automationToolError(err)
	}
	out := listAutomationRunsOutput{Runs: make([]map[string]any, 0, len(res.Msg.GetRuns())), NextPageToken: res.Msg.GetNextPageToken()}
	for _, run := range res.Msg.GetRuns() {
		out.Runs = append(out.Runs, protoToMap(visibleRun(run)))
	}
	return nil, out, nil
}

type getAutomationRunInput struct {
	RunID string `json:"run_id" jsonschema:"the automation run id"`
}

type getAutomationRunOutput struct {
	Run   map[string]any   `json:"run"`
	Steps []map[string]any `json:"steps"`
}

func (s *Service) getAutomationRun(ctx context.Context, _ *mcp.CallToolRequest, in getAutomationRunInput) (*mcp.CallToolResult, getAutomationRunOutput, error) {
	runID := strings.TrimSpace(in.RunID)
	if runID == "" {
		return nil, getAutomationRunOutput{}, errors.New("run_id is required")
	}
	run, err := s.automations.GetAutomationRun(ctx, connect.NewRequest(&agentsv1.GetAutomationRunRequest{Id: runID}))
	if err != nil {
		return nil, getAutomationRunOutput{}, automationToolError(err)
	}
	steps, err := s.automations.ListAutomationStepRuns(ctx, connect.NewRequest(&agentsv1.ListAutomationStepRunsRequest{RunId: runID}))
	if err != nil {
		return nil, getAutomationRunOutput{}, automationToolError(err)
	}
	out := getAutomationRunOutput{Run: protoToMap(visibleRun(run.Msg.GetRun())), Steps: make([]map[string]any, 0, len(steps.Msg.GetStepRuns()))}
	for _, step := range steps.Msg.GetStepRuns() {
		out.Steps = append(out.Steps, protoToMap(visibleStepRun(step)))
	}
	return nil, out, nil
}

// visibleRun hides what a webhook-triggered run received: the trigger payload
// is whatever the caller posted, and it is outside the MCP's read surface.
func visibleRun(run *agentsv1.AutomationRun) *agentsv1.AutomationRun {
	visible := proto.Clone(run).(*agentsv1.AutomationRun)
	if visible.GetTriggerType() == agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_WEBHOOK {
		visible.TriggerPayloadJson = ""
	}
	return visible
}

// visibleStepRun drops the recorded input and output of webhook steps: they
// hold the request URL, headers and payload and the receiver's response.
func visibleStepRun(step *agentsv1.AutomationStepRun) *agentsv1.AutomationStepRun {
	visible := proto.Clone(step).(*agentsv1.AutomationStepRun)
	if visible.GetStepType() == agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK {
		visible.InputJson = ""
		visible.OutputJson = ""
		visible.Error = ""
	}
	return visible
}
