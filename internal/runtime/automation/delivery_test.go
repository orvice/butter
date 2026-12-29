package automation

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/runtime/runner"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type fakeTelegram struct {
	mu    sync.Mutex
	sends []telegramSend
	err   error
}

type telegramSend struct{ workspaceID, destinationID, text string }

func (f *fakeTelegram) SendToDestination(_ context.Context, workspaceID, destinationID, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends = append(f.sends, telegramSend{workspaceID, destinationID, text})
	return f.err
}

func (f *fakeTelegram) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sends)
}

func telegramAutomation(name string, notifyOn agentsv1.AutomationNotifyOn) *agentsv1.Automation {
	return &agentsv1.Automation{
		Name:        name,
		Enabled:     true,
		WorkspaceId: "ws1",
		Trigger:     &agentsv1.AutomationTrigger{Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL},
		Delivery: &agentsv1.AutomationDelivery{
			Type:                  agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION,
			TelegramDestinationId: "dest-1",
		},
		NotifyOn: notifyOn,
		Steps: []*agentsv1.AutomationStep{
			{Name: "ask", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT, InvokeAgent: &agentsv1.AutomationInvokeAgentStep{AgentId: "agent1-id", Input: "go"}},
		},
	}
}

func newDeliveryEngine(t *testing.T) (*Engine, *MemoryDefinitionRepo, *MemoryRunRepo, *engineRunner, *fakeTelegram) {
	t.Helper()
	defRepo := NewMemoryDefinitionRepo()
	runRepo := NewMemoryRunRepo()
	runnerSvc := &engineRunner{outputs: []string{"daily report"}}
	engine := NewEngine(defRepo, runRepo, NewMemoryStepRunRepo(), EngineOptions{Runner: runnerSvc})
	telegram := &fakeTelegram{}
	engine.SetTelegramDelivery(telegram)
	return engine, defRepo, runRepo, runnerSvc, telegram
}

func TestDeliveryFollowsNotifyOn(t *testing.T) {
	for _, tc := range []struct {
		name      string
		notifyOn  agentsv1.AutomationNotifyOn
		fail      bool
		wantSends int
	}{
		{"always on success", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_ALWAYS, false, 1},
		{"unspecified delivers like always", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_UNSPECIFIED, false, 1},
		{"failure policy skips success", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_FAILURE, false, 0},
		{"failure policy delivers failure", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_FAILURE, true, 1},
		{"success policy skips failure", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_SUCCESS, true, 0},
		{"success policy delivers success", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_SUCCESS, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine, _, _, runnerSvc, telegram := newDeliveryEngine(t)
			if tc.fail {
				runnerSvc.errs = []error{errors.New("agent exploded")}
			}
			run, err := engine.Execute(t.Context(), telegramAutomation("report", tc.notifyOn), agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL, "{}")
			if err != nil {
				t.Fatal(err)
			}
			wantStatus := agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED
			if tc.fail {
				wantStatus = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED
			}
			if run.GetStatus() != wantStatus {
				t.Fatalf("status = %s, want %s", run.GetStatus(), wantStatus)
			}
			if got := telegram.count(); got != tc.wantSends {
				t.Fatalf("telegram sends = %d, want %d", got, tc.wantSends)
			}
			if tc.wantSends == 1 {
				send := telegram.sends[0]
				if send.workspaceID != "ws1" || send.destinationID != "dest-1" {
					t.Fatalf("send went to %+v", send)
				}
				if !strings.Contains(send.text, run.GetId()) {
					t.Fatalf("message should carry the run id %s: %q", run.GetId(), send.text)
				}
				if tc.fail && !strings.Contains(send.text, "agent exploded") {
					t.Fatalf("failure message should carry the error: %q", send.text)
				}
				if !tc.fail && !strings.Contains(send.text, "daily report") {
					t.Fatalf("success message should carry the agent response: %q", send.text)
				}
			}
		})
	}
}

func TestDeliverySkippedRunIsNotDelivered(t *testing.T) {
	engine, _, _, _, telegram := newDeliveryEngine(t)
	a := telegramAutomation("report", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_ALWAYS)
	a.Conditions = []*agentsv1.AutomationCondition{{
		Selector: "payload.kind", Operator: agentsv1.AutomationConditionOperator_AUTOMATION_CONDITION_OPERATOR_EQUALS, Value: "incident",
	}}
	run, err := engine.Execute(t.Context(), a, agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL, `{"kind":"other"}`)
	if err != nil {
		t.Fatal(err)
	}
	if run.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED {
		t.Fatalf("status = %s, want SKIPPED", run.GetStatus())
	}
	if telegram.count() != 0 {
		t.Fatal("a skipped run was delivered")
	}
}

// A paused run's question is delivered whatever the notify policy says, with
// the coordinates a human replies to; the reply's outcome is delivered after.
func TestDeliveryWaitingInputQuestionAndResume(t *testing.T) {
	engine, defRepo, runRepo, runnerSvc, telegram := newDeliveryEngine(t)
	a := telegramAutomation("approval", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_FAILURE)
	if err := defRepo.Create(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	runnerSvc.outputs = []string{"Approve deploy? (yes/no)"}
	runnerSvc.pending = []runner.PendingInput{{InterruptID: "call-1", Question: "Approve deploy? (yes/no)"}}

	run, err := engine.Execute(t.Context(), a, agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if run.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT {
		t.Fatalf("status = %s, want WAITING_INPUT", run.GetStatus())
	}
	if telegram.count() != 1 {
		t.Fatalf("waiting question deliveries = %d, want 1 despite notify_on FAILURE", telegram.count())
	}
	question := telegram.sends[0].text
	for _, want := range []string{"Approve deploy?", "ReplySession", run.GetSessionId(), "agent_id=agent1-id"} {
		if !strings.Contains(question, want) {
			t.Fatalf("question message missing %q: %q", want, question)
		}
	}

	// The human answers: the run completes. notify_on FAILURE keeps the
	// successful outcome quiet.
	engine.HandleTurn(&agentsv1.ContextInfo{
		WorkspaceId: "ws1", ChannelName: run.GetSessionAppName(), UserId: run.GetSessionUserId(), SessionId: run.GetSessionId(),
	}, &runner.TurnResult{Output: "Deploy approved."}, nil)
	got, err := runRepo.Get(t.Context(), "ws1", run.GetId())
	if err != nil {
		t.Fatal(err)
	}
	if got.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED {
		t.Fatalf("status after reply = %s, want SUCCEEDED", got.GetStatus())
	}
	if telegram.count() != 1 {
		t.Fatalf("deliveries after quiet success = %d, want still 1", telegram.count())
	}

	// With the ALWAYS policy the resumed outcome is delivered too.
	always := telegramAutomation("approval-always", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_ALWAYS)
	if err := defRepo.Create(t.Context(), always); err != nil {
		t.Fatal(err)
	}
	run2, err := engine.Execute(t.Context(), always, agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL, "{}")
	if err != nil {
		t.Fatal(err)
	}
	engine.HandleTurn(&agentsv1.ContextInfo{
		WorkspaceId: "ws1", ChannelName: run2.GetSessionAppName(), UserId: run2.GetSessionUserId(), SessionId: run2.GetSessionId(),
	}, &runner.TurnResult{Output: "All good."}, nil)
	if telegram.count() != 3 {
		t.Fatalf("deliveries = %d, want 3 (question, question, resumed outcome)", telegram.count())
	}
	if last := telegram.sends[2].text; !strings.Contains(last, "succeeded") {
		t.Fatalf("resumed outcome message = %q", last)
	}
}

func TestDeliveryTelegramFailureDoesNotFailTheRun(t *testing.T) {
	engine, _, _, _, telegram := newDeliveryEngine(t)
	telegram.err = errors.New("destination is disabled")
	run, err := engine.Execute(t.Context(), telegramAutomation("report", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_ALWAYS), agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if run.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED {
		t.Fatalf("status = %s; a delivery error must not change the run's outcome", run.GetStatus())
	}
	if telegram.count() != 1 {
		t.Fatalf("send attempts = %d, want 1", telegram.count())
	}
}

func TestDeliveryWebhookPayload(t *testing.T) {
	defRepo := NewMemoryDefinitionRepo()
	httpClient := &engineHTTPClient{statuses: []int{http.StatusNoContent}}
	engine := NewEngine(defRepo, NewMemoryRunRepo(), NewMemoryStepRunRepo(), EngineOptions{
		Runner:     &engineRunner{outputs: []string{"daily report"}},
		HTTPClient: httpClient,
	})
	a := telegramAutomation("report", agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_ALWAYS)
	a.Delivery = &agentsv1.AutomationDelivery{
		Type:       agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_WEBHOOK,
		WebhookUrl: "https://example.test/result",
	}
	if _, err := engine.Execute(t.Context(), a, agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL, "{}"); err != nil {
		t.Fatal(err)
	}
	if httpClient.calls != 1 {
		t.Fatalf("webhook calls = %d, want 1", httpClient.calls)
	}
}

func TestValidateDelivery(t *testing.T) {
	for _, tc := range []struct {
		name    string
		d       *agentsv1.AutomationDelivery
		wantErr bool
	}{
		{"nil", nil, false},
		{"log", &agentsv1.AutomationDelivery{Type: agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_LOG}, false},
		{"webhook without url", &agentsv1.AutomationDelivery{Type: agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_WEBHOOK}, true},
		{"notify group without name", &agentsv1.AutomationDelivery{Type: agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP}, true},
		{"telegram without destination", &agentsv1.AutomationDelivery{Type: agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION}, true},
		{"telegram", &agentsv1.AutomationDelivery{Type: agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION, TelegramDestinationId: "d"}, false},
	} {
		if err := ValidateDelivery(tc.d); (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr %t", tc.name, err, tc.wantErr)
		}
	}
}
