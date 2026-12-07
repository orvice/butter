package system

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	wsctx "go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// AutomationService is the slice of AutomationService the system agent's
// tools call. Every tool goes through it, so a write made by the agent passes
// the same workspace scoping, definition validation and scheduling as one made
// from the Dashboard or the Workspace MCP.
type AutomationService interface {
	ListAutomations(context.Context, *connect.Request[agentsv1.ListAutomationsRequest]) (*connect.Response[agentsv1.ListAutomationsResponse], error)
	GetAutomation(context.Context, *connect.Request[agentsv1.GetAutomationRequest]) (*connect.Response[agentsv1.GetAutomationResponse], error)
	CreateAutomation(context.Context, *connect.Request[agentsv1.CreateAutomationRequest]) (*connect.Response[agentsv1.CreateAutomationResponse], error)
	UpdateAutomation(context.Context, *connect.Request[agentsv1.UpdateAutomationRequest]) (*connect.Response[agentsv1.UpdateAutomationResponse], error)
	DeleteAutomation(context.Context, *connect.Request[agentsv1.DeleteAutomationRequest]) (*connect.Response[agentsv1.DeleteAutomationResponse], error)
	RunAutomationNow(context.Context, *connect.Request[agentsv1.RunAutomationNowRequest]) (*connect.Response[agentsv1.RunAutomationNowResponse], error)
	ListAutomationRuns(context.Context, *connect.Request[agentsv1.ListAutomationRunsRequest]) (*connect.Response[agentsv1.ListAutomationRunsResponse], error)
	GetAutomationRun(context.Context, *connect.Request[agentsv1.GetAutomationRunRequest]) (*connect.Response[agentsv1.GetAutomationRunResponse], error)
	ListAutomationStepRuns(context.Context, *connect.Request[agentsv1.ListAutomationStepRunsRequest]) (*connect.Response[agentsv1.ListAutomationStepRunsResponse], error)
}

// automationCtx scopes a tool call to the workspace the conversation runs in.
// The agent never names a workspace: it can only act on its own.
func automationCtx(tc agent.Context) (context.Context, error) {
	id, ok := wsctx.FromContext(tc)
	if !ok {
		return nil, errors.New("this conversation has no workspace; automations cannot be managed from here")
	}
	return wsctx.WithID(tc, id), nil
}

type automationStepInfo struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	AgentID string `json:"agent_id,omitempty"`
	Input   string `json:"input,omitempty"`
}

type automationInfo struct {
	Name        string               `json:"name"`
	Version     string               `json:"version,omitempty"`
	Enabled     bool                 `json:"enabled"`
	TriggerType string               `json:"trigger_type"`
	Schedule    string               `json:"schedule,omitempty"`
	Timezone    string               `json:"timezone,omitempty"`
	NotifyOn    string               `json:"notify_on,omitempty"`
	Delivery    string               `json:"delivery,omitempty"`
	Steps       []automationStepInfo `json:"steps,omitempty"`
}

// summarizeAutomation never includes webhook URLs, headers or payloads: they
// can carry credentials and the model has no need for them.
func summarizeAutomation(a *agentsv1.Automation) automationInfo {
	info := automationInfo{
		Name:        a.GetName(),
		Version:     a.GetVersion(),
		Enabled:     a.GetEnabled(),
		TriggerType: a.GetTrigger().GetType().String(),
		Schedule:    a.GetTrigger().GetSchedule().GetSchedule(),
		Timezone:    a.GetTrigger().GetSchedule().GetTimezone(),
		NotifyOn:    a.GetNotifyOn().String(),
		Delivery:    a.GetDelivery().GetType().String(),
	}
	for _, step := range a.GetSteps() {
		si := automationStepInfo{Name: step.GetName(), Type: step.GetType().String()}
		if step.GetType() == agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT {
			si.AgentID = step.GetInvokeAgent().GetAgentId()
			si.Input = step.GetInvokeAgent().GetInput()
		}
		info.Steps = append(info.Steps, si)
	}
	return info
}

func toolErr(err error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		if connectErr.Code() == connect.CodeAborted {
			return errors.New("the automation changed since it was read; read it again and retry")
		}
		return errors.New(connectErr.Message())
	}
	return err
}

// --- list / get ---

type listAutomationsArgs struct{}

type listAutomationsResult struct {
	Automations []automationInfo `json:"automations"`
}

func newListAutomationsTool(svc AutomationService) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "list_automations",
		Description: "List the automations of this workspace with their trigger, schedule, steps and enabled status.",
	}, func(tc agent.Context, _ listAutomationsArgs) (listAutomationsResult, error) {
		ctx, err := automationCtx(tc)
		if err != nil {
			return listAutomationsResult{}, err
		}
		res, err := svc.ListAutomations(ctx, connect.NewRequest(&agentsv1.ListAutomationsRequest{}))
		if err != nil {
			return listAutomationsResult{}, toolErr(err)
		}
		out := listAutomationsResult{Automations: make([]automationInfo, 0, len(res.Msg.GetAutomations()))}
		for _, a := range res.Msg.GetAutomations() {
			out.Automations = append(out.Automations, summarizeAutomation(a))
		}
		return out, nil
	})
}

type getAutomationArgs struct {
	Name string `json:"name" jsonschema:"name of the automation"`
}

func newGetAutomationTool(svc AutomationService) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "get_automation",
		Description: "Get one automation of this workspace, including its version.",
	}, func(tc agent.Context, args getAutomationArgs) (automationInfo, error) {
		ctx, err := automationCtx(tc)
		if err != nil {
			return automationInfo{}, err
		}
		res, err := svc.GetAutomation(ctx, connect.NewRequest(&agentsv1.GetAutomationRequest{Name: strings.TrimSpace(args.Name)}))
		if err != nil {
			return automationInfo{}, toolErr(err)
		}
		return summarizeAutomation(res.Msg.GetAutomation()), nil
	})
}

// --- create ---

type createAutomationArgs struct {
	Name     string `json:"name" jsonschema:"unique name for the automation"`
	Schedule string `json:"schedule" jsonschema:"cron expression in 5-field format, e.g. 0 9 * * *"`
	Timezone string `json:"timezone,omitempty" jsonschema:"IANA timezone, e.g. Asia/Shanghai; defaults to UTC"`
	AgentID  string `json:"agent_id" jsonschema:"immutable agent_id of the agent to run on each trigger"`
	Input    string `json:"input,omitempty" jsonschema:"message sent to the agent on each run"`
	Enabled  *bool  `json:"enabled,omitempty" jsonschema:"defaults to true"`
}

type automationResult struct {
	Success    bool            `json:"success"`
	Message    string          `json:"message"`
	Automation *automationInfo `json:"automation,omitempty"`
}

func newCreateAutomationTool(svc AutomationService) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "create_automation",
		Description: "Create an automation that runs one agent on a cron schedule in this workspace.",
	}, func(tc agent.Context, args createAutomationArgs) (automationResult, error) {
		ctx, err := automationCtx(tc)
		if err != nil {
			return automationResult{}, err
		}
		enabled := true
		if args.Enabled != nil {
			enabled = *args.Enabled
		}
		res, err := svc.CreateAutomation(ctx, connect.NewRequest(&agentsv1.CreateAutomationRequest{
			Automation: &agentsv1.Automation{
				Name:    strings.TrimSpace(args.Name),
				Enabled: enabled,
				Trigger: &agentsv1.AutomationTrigger{
					Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
					Schedule: &agentsv1.AutomationScheduleTrigger{
						Schedule: strings.TrimSpace(args.Schedule),
						Timezone: strings.TrimSpace(args.Timezone),
					},
				},
				Steps: []*agentsv1.AutomationStep{{
					Name: "run-agent",
					Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT,
					InvokeAgent: &agentsv1.AutomationInvokeAgentStep{
						AgentId: strings.TrimSpace(args.AgentID),
						Input:   args.Input,
					},
				}},
			},
		}))
		if err != nil {
			return automationResult{Message: toolErr(err).Error()}, nil
		}
		info := summarizeAutomation(res.Msg.GetAutomation())
		return automationResult{Success: true, Message: fmt.Sprintf("Automation %q created", args.Name), Automation: &info}, nil
	})
}

// --- update ---

type updateAutomationArgs struct {
	Name            string `json:"name" jsonschema:"name of the automation to update"`
	ExpectedVersion string `json:"expected_version,omitempty" jsonschema:"version from get_automation; the update fails if the automation changed since"`
	Schedule        string `json:"schedule,omitempty" jsonschema:"new cron expression"`
	Timezone        string `json:"timezone,omitempty" jsonschema:"new IANA timezone"`
	AgentID         string `json:"agent_id,omitempty" jsonschema:"new agent_id for the agent step"`
	Input           string `json:"input,omitempty" jsonschema:"new message for the agent step"`
	Enabled         *bool  `json:"enabled,omitempty" jsonschema:"enable or disable the automation"`
}

func newUpdateAutomationTool(svc AutomationService) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "update_automation",
		Description: "Change an automation's schedule, agent step or enabled status. Only the fields given change; everything else is kept. Pass expected_version from get_automation to refuse a stale update.",
	}, func(tc agent.Context, args updateAutomationArgs) (automationResult, error) {
		ctx, err := automationCtx(tc)
		if err != nil {
			return automationResult{}, err
		}
		got, err := svc.GetAutomation(ctx, connect.NewRequest(&agentsv1.GetAutomationRequest{Name: strings.TrimSpace(args.Name)}))
		if err != nil {
			return automationResult{Message: toolErr(err).Error()}, nil
		}
		a := got.Msg.GetAutomation()
		patch := &agentsv1.Automation{Name: a.GetName()}
		var paths []string
		if args.Enabled != nil {
			patch.Enabled = *args.Enabled
			paths = append(paths, "enabled")
		}
		if args.Schedule != "" || args.Timezone != "" {
			trigger := a.GetTrigger()
			if trigger.GetType() != agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE {
				return automationResult{Message: "automation does not have a schedule trigger"}, nil
			}
			if args.Schedule != "" {
				trigger.Schedule.Schedule = strings.TrimSpace(args.Schedule)
			}
			if args.Timezone != "" {
				trigger.Schedule.Timezone = strings.TrimSpace(args.Timezone)
			}
			patch.Trigger = trigger
			paths = append(paths, "trigger")
		}
		if args.AgentID != "" || args.Input != "" {
			changed := false
			for _, step := range a.GetSteps() {
				if step.GetType() != agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT {
					continue
				}
				if args.AgentID != "" {
					step.GetInvokeAgent().AgentId = strings.TrimSpace(args.AgentID)
				}
				if args.Input != "" {
					step.GetInvokeAgent().Input = args.Input
				}
				changed = true
				break
			}
			if !changed {
				return automationResult{Message: "automation has no agent step"}, nil
			}
			patch.Steps = a.GetSteps()
			paths = append(paths, "steps")
		}
		if len(paths) == 0 {
			return automationResult{Message: "nothing to change"}, nil
		}
		expected := strings.TrimSpace(args.ExpectedVersion)
		if expected == "" {
			// The read above is the baseline: a change that landed since fails
			// instead of being overwritten.
			expected = a.GetVersion()
		}
		res, err := svc.UpdateAutomation(ctx, connect.NewRequest(&agentsv1.UpdateAutomationRequest{
			Automation:      patch,
			ExpectedVersion: expected,
			UpdateMask:      &fieldmaskpb.FieldMask{Paths: paths},
		}))
		if err != nil {
			return automationResult{Message: toolErr(err).Error()}, nil
		}
		info := summarizeAutomation(res.Msg.GetAutomation())
		return automationResult{Success: true, Message: fmt.Sprintf("Automation %q updated", args.Name), Automation: &info}, nil
	})
}

// --- delete ---

type deleteAutomationArgs struct {
	Name string `json:"name" jsonschema:"name of the automation to delete"`
}

func newDeleteAutomationTool(svc AutomationService) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "delete_automation",
		Description: "Delete an automation of this workspace by name.",
	}, func(tc agent.Context, args deleteAutomationArgs) (automationResult, error) {
		ctx, err := automationCtx(tc)
		if err != nil {
			return automationResult{}, err
		}
		if _, err := svc.DeleteAutomation(ctx, connect.NewRequest(&agentsv1.DeleteAutomationRequest{Name: strings.TrimSpace(args.Name)})); err != nil {
			return automationResult{Message: toolErr(err).Error()}, nil
		}
		return automationResult{Success: true, Message: fmt.Sprintf("Automation %q deleted", args.Name)}, nil
	})
}

// --- run / runs ---

type runAutomationArgs struct {
	Name string `json:"name" jsonschema:"name of the automation to run now"`
}

type automationRunInfo struct {
	ID             string `json:"id"`
	AutomationName string `json:"automation_name"`
	Trigger        string `json:"trigger"`
	Status         string `json:"status"`
	Error          string `json:"error,omitempty"`
	StartedAt      string `json:"started_at,omitempty"`
	DurationMs     int64  `json:"duration_ms,omitempty"`
}

func summarizeRun(r *agentsv1.AutomationRun) automationRunInfo {
	info := automationRunInfo{
		ID:             r.GetId(),
		AutomationName: r.GetAutomationName(),
		Trigger:        r.GetTriggerType().String(),
		Status:         r.GetStatus().String(),
		Error:          r.GetError(),
		DurationMs:     r.GetDurationMs(),
	}
	if r.GetStartedAt() != nil {
		info.StartedAt = r.GetStartedAt().AsTime().Format("2006-01-02T15:04:05Z")
	}
	return info
}

type runAutomationResult struct {
	Success bool               `json:"success"`
	Message string             `json:"message"`
	Run     *automationRunInfo `json:"run,omitempty"`
}

func newRunAutomationTool(svc AutomationService) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "run_automation",
		Description: "Start an automation now, regardless of its schedule. Returns the run; follow it with get_automation_run.",
	}, func(tc agent.Context, args runAutomationArgs) (runAutomationResult, error) {
		ctx, err := automationCtx(tc)
		if err != nil {
			return runAutomationResult{}, err
		}
		res, err := svc.RunAutomationNow(ctx, connect.NewRequest(&agentsv1.RunAutomationNowRequest{Name: strings.TrimSpace(args.Name)}))
		if err != nil {
			return runAutomationResult{Message: toolErr(err).Error()}, nil
		}
		info := summarizeRun(res.Msg.GetRun())
		return runAutomationResult{Success: true, Message: "Run started", Run: &info}, nil
	})
}

type listAutomationRunsArgs struct {
	AutomationName string `json:"automation_name,omitempty" jsonschema:"optional automation name; empty lists runs of every automation"`
	Limit          int32  `json:"limit,omitempty" jsonschema:"maximum runs to return, default 20"`
}

type listAutomationRunsResult struct {
	Runs []automationRunInfo `json:"runs"`
}

func newListAutomationRunsTool(svc AutomationService) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "list_automation_runs",
		Description: "List recent automation runs of this workspace, newest first, optionally for one automation.",
	}, func(tc agent.Context, args listAutomationRunsArgs) (listAutomationRunsResult, error) {
		ctx, err := automationCtx(tc)
		if err != nil {
			return listAutomationRunsResult{}, err
		}
		res, err := svc.ListAutomationRuns(ctx, connect.NewRequest(&agentsv1.ListAutomationRunsRequest{
			AutomationName: strings.TrimSpace(args.AutomationName),
			PageSize:       args.Limit,
		}))
		if err != nil {
			return listAutomationRunsResult{}, toolErr(err)
		}
		out := listAutomationRunsResult{Runs: make([]automationRunInfo, 0, len(res.Msg.GetRuns()))}
		for _, r := range res.Msg.GetRuns() {
			out.Runs = append(out.Runs, summarizeRun(r))
		}
		return out, nil
	})
}

type getAutomationRunArgs struct {
	RunID string `json:"run_id" jsonschema:"id of the run"`
}

type automationStepRunInfo struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Output string `json:"output,omitempty"`
}

type getAutomationRunResult struct {
	Run   automationRunInfo       `json:"run"`
	Steps []automationStepRunInfo `json:"steps"`
}

func newGetAutomationRunTool(svc AutomationService) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "get_automation_run",
		Description: "Get one automation run and the status of each of its steps.",
	}, func(tc agent.Context, args getAutomationRunArgs) (getAutomationRunResult, error) {
		ctx, err := automationCtx(tc)
		if err != nil {
			return getAutomationRunResult{}, err
		}
		runID := strings.TrimSpace(args.RunID)
		run, err := svc.GetAutomationRun(ctx, connect.NewRequest(&agentsv1.GetAutomationRunRequest{Id: runID}))
		if err != nil {
			return getAutomationRunResult{}, toolErr(err)
		}
		steps, err := svc.ListAutomationStepRuns(ctx, connect.NewRequest(&agentsv1.ListAutomationStepRunsRequest{RunId: runID}))
		if err != nil {
			return getAutomationRunResult{}, toolErr(err)
		}
		out := getAutomationRunResult{Run: summarizeRun(run.Msg.GetRun())}
		for _, s := range steps.Msg.GetStepRuns() {
			si := automationStepRunInfo{Name: s.GetStepName(), Type: s.GetStepType().String(), Status: s.GetStatus().String(), Error: s.GetError()}
			// Only agent steps carry text meant for a reader; webhook steps hold
			// request and response data that can include credentials.
			if s.GetStepType() == agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT {
				si.Output = s.GetOutputJson()
			}
			out.Steps = append(out.Steps, si)
		}
		return out, nil
	})
}
