package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"butterfly.orx.me/core/log"

	"go.orx.me/apps/butter/internal/notify"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// deliveryTimeout bounds each delivery target; a slow receiver must not hold a
// run (or the resume path) open.
var deliveryTimeout = 10 * time.Second

// ValidateDelivery checks an automation's delivery configuration before it is
// saved. A nil delivery is valid: the outcome is only logged.
func ValidateDelivery(d *agentsv1.AutomationDelivery) error {
	if d == nil {
		return nil
	}
	switch d.GetType() {
	case agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_UNSPECIFIED,
		agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_LOG:
		return nil
	case agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_WEBHOOK:
		if strings.TrimSpace(d.GetWebhookUrl()) == "" {
			return fmt.Errorf("delivery.webhook_url is required for WEBHOOK delivery")
		}
	case agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP:
		if strings.TrimSpace(d.GetNotifyGroupName()) == "" {
			return fmt.Errorf("delivery.notify_group_name is required for NOTIFY_GROUP delivery")
		}
	case agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION:
		if strings.TrimSpace(d.GetTelegramDestinationId()) == "" {
			return fmt.Errorf("delivery.telegram_destination_id is required for TELEGRAM_DESTINATION delivery")
		}
	default:
		return fmt.Errorf("delivery.type is unsupported")
	}
	return nil
}

// shouldDeliver applies the notify policy to a run's outcome. A run paused on
// a Human Input node is always delivered: suppressing the question would
// leave the run waiting with nobody told. SKIPPED runs (a concurrency or
// condition skip, not a result) are never delivered.
func shouldDeliver(a *agentsv1.Automation, run *agentsv1.AutomationRun) bool {
	switch run.GetStatus() {
	case agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT:
		return true
	case agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED,
		agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING,
		agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_UNSPECIFIED:
		return false
	}
	switch a.GetNotifyOn() {
	case agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_FAILURE:
		return run.GetStatus() == agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED ||
			run.GetStatus() == agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_CANCELLED
	case agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_SUCCESS:
		return run.GetStatus() == agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED
	default:
		return true
	}
}

func runStatusName(run *agentsv1.AutomationRun) string {
	switch run.GetStatus() {
	case agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED:
		return "failed"
	case agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED:
		return "skipped"
	case agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_CANCELLED:
		return "cancelled"
	case agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT:
		return "waiting_input"
	case agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING:
		return "running"
	default:
		return "succeeded"
	}
}

// replyCoordinates renders the ReplySession coordinates a human needs to
// answer a WAITING_INPUT run; empty for every other status.
func replyCoordinates(run *agentsv1.AutomationRun) string {
	if run.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT {
		return ""
	}
	agentRef := "agent_name=" + run.GetAgentName()
	if id := run.GetAgentId(); id != "" {
		agentRef = "agent_id=" + id
	}
	return fmt.Sprintf(
		"Answer via SessionService.ReplySession: %s app_name=%s user_id=%s session_id=%s",
		agentRef, run.GetSessionAppName(), run.GetSessionUserId(), run.GetSessionId(),
	)
}

// resultText is the human-readable body of a run's outcome: the last step's
// response when it has one, else the run error or skip reason.
func (e *Engine) resultText(ctx context.Context, run *agentsv1.AutomationRun) string {
	var body string
	if e.stepRepo != nil {
		if steps, err := e.stepRepo.ListByRun(ctx, run.GetWorkspaceId(), run.GetId()); err == nil {
			for i := len(steps) - 1; i >= 0; i-- {
				if text := stepResponseText(steps[i]); text != "" {
					body = text
					break
				}
			}
		}
	}
	if body == "" {
		body = run.GetError()
	}
	return body
}

// stepResponseText extracts the agent response from an invoke_agent step's
// stored output. Other step types carry no user-facing text.
func stepResponseText(step *agentsv1.AutomationStepRun) string {
	if step.GetStepType() != agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT {
		return ""
	}
	var out struct {
		Response string `json:"response"`
	}
	if err := json.Unmarshal([]byte(step.GetOutputJson()), &out); err != nil {
		return ""
	}
	return strings.TrimSpace(out.Response)
}

func (e *Engine) deliveryMessage(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun) (title, text string) {
	title = fmt.Sprintf("Automation %s: %s", a.GetName(), runStatusName(run))
	text = e.resultText(ctx, run)
	if run.GetError() != "" && !strings.Contains(text, run.GetError()) {
		if text != "" {
			text += "\n"
		}
		text += run.GetError()
	}
	text += fmt.Sprintf("\nRun: %s", run.GetId())
	if coords := replyCoordinates(run); coords != "" {
		text += "\n" + coords
	}
	return title, strings.TrimSpace(text)
}

// deliver sends a run's outcome to the automation's delivery target. It never
// fails the run: a delivery error is logged, because the run's own record is
// what operators read to learn what happened.
func (e *Engine) deliver(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun) {
	if a == nil || run == nil || !shouldDeliver(a, run) {
		return
	}
	logger := log.FromContext(ctx)
	// Delivery outlives a cancelled run: the cancellation itself is an outcome.
	ctx = context.WithoutCancel(ctx)
	delivery := a.GetDelivery()
	fields := []any{"automation", a.GetName(), "workspace_id", a.GetWorkspaceId(), "run_id", run.GetId(), "status", runStatusName(run)}

	switch delivery.GetType() {
	case agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_WEBHOOK:
		e.deliverWebhook(ctx, a, run, fields)
	case agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP:
		e.deliverNotifyGroup(ctx, a, run, fields)
	case agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION:
		e.deliverTelegram(ctx, a, run, fields)
	default:
		title, text := e.deliveryMessage(ctx, a, run)
		logger.Info("automation run result", append(fields, "title", title, "output", text)...)
	}
}

func (e *Engine) deliverTelegram(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, fields []any) {
	logger := log.FromContext(ctx)
	destinationID := a.GetDelivery().GetTelegramDestinationId()
	if e.telegram == nil {
		logger.Error("telegram destination delivery configured but sender is not available", fields...)
		return
	}
	if destinationID == "" {
		logger.Error("telegram destination delivery configured without a destination", fields...)
		return
	}
	title, text := e.deliveryMessage(ctx, a, run)
	sendCtx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	defer cancel()
	// An unavailable Destination is reported, never silently skipped or
	// redirected: a result that quietly goes nowhere looks like a run that
	// never happened.
	if err := e.telegram.SendToDestination(sendCtx, a.GetWorkspaceId(), destinationID, title+"\n"+text); err != nil {
		logger.Error("telegram destination delivery failed", append(fields, "destination_id", destinationID, "err", err)...)
		return
	}
	logger.Info("telegram destination delivery succeeded", append(fields, "destination_id", destinationID)...)
}

func (e *Engine) deliverNotifyGroup(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, fields []any) {
	logger := log.FromContext(ctx)
	name := a.GetDelivery().GetNotifyGroupName()
	if name == "" {
		logger.Error("notify group delivery configured but no notify_group_name set", fields...)
		return
	}
	if e.notifyGroupRepo == nil || e.notifier == nil {
		logger.Error("notify group delivery configured but notifier is not available", fields...)
		return
	}
	group, err := e.notifyGroupRepo.GetNotifyGroup(ctx, a.GetWorkspaceId(), name)
	if err != nil {
		logger.Error("failed to load notify group for automation delivery", append(fields, "notify_group", name, "err", err)...)
		return
	}
	if !group.GetEnabled() {
		logger.Info("skipping disabled notify group", append(fields, "notify_group", name)...)
		return
	}
	title, text := e.deliveryMessage(ctx, a, run)
	msg := notify.Message{Title: title, Text: text}
	for _, target := range group.GetTargets() {
		if target == nil || !target.GetEnabled() {
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, deliveryTimeout)
		err := e.notifier.Send(sendCtx, a.GetWorkspaceId(), target, msg)
		cancel()
		if err != nil {
			logger.Error("notify group target delivery failed",
				append(fields, "notify_group", name, "target", target.GetName(), "type", target.GetType().String(), "err", err)...)
			continue
		}
		logger.Info("notify group target delivered",
			append(fields, "notify_group", name, "target", target.GetName(), "type", target.GetType().String())...)
	}
}

func (e *Engine) deliverWebhook(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, fields []any) {
	logger := log.FromContext(ctx)
	url := a.GetDelivery().GetWebhookUrl()
	if url == "" {
		logger.Error("webhook delivery configured but no webhook_url set", fields...)
		return
	}
	if e.httpClient == nil {
		logger.Error("webhook delivery configured but http client is not available", fields...)
		return
	}
	payload := map[string]string{
		"run_id":          run.GetId(),
		"automation_name": run.GetAutomationName(),
		"output":          e.resultText(ctx, run),
		"error":           run.GetError(),
		"executed_at":     run.GetStartedAt().AsTime().Format(time.RFC3339),
		"status":          runStatusName(run),
	}
	if run.GetStatus() == agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT {
		payload["agent_name"] = run.GetAgentName()
		payload["agent_id"] = run.GetAgentId()
		payload["session_app_name"] = run.GetSessionAppName()
		payload["session_user_id"] = run.GetSessionUserId()
		payload["session_id"] = run.GetSessionId()
	}
	body, err := json.Marshal(payload)
	if err != nil {
		logger.Error("failed to marshal webhook payload", append(fields, "err", err)...)
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		logger.Error("webhook delivery request invalid", append(fields, "err", err)...)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.httpClient.Do(req)
	if err != nil {
		logger.Error("webhook delivery failed", append(fields, "err", err)...)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		logger.Error("webhook delivery returned non-success status", append(fields, "status_code", resp.StatusCode)...)
		return
	}
	logger.Info("webhook delivery succeeded", append(fields, "status_code", resp.StatusCode)...)
}
