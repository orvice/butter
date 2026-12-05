package automation

import (
	"context"
	"testing"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestSchedulerRegistersEnabledScheduleAutomations(t *testing.T) {
	ctx := context.Background()
	defRepo := NewMemoryDefinitionRepo()
	runRepo := NewMemoryRunRepo()
	stepRepo := NewMemoryStepRunRepo()
	engine := NewEngine(defRepo, runRepo, stepRepo, EngineOptions{})
	enabled := scheduleAutomation("enabled", true)
	disabled := scheduleAutomation("disabled", false)
	manual := &agentsv1.Automation{
		Name:        "manual",
		Enabled:     true,
		WorkspaceId: "ws1",
		Trigger:     &agentsv1.AutomationTrigger{Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL},
	}
	for _, a := range []*agentsv1.Automation{enabled, disabled, manual} {
		if err := defRepo.Create(ctx, a); err != nil {
			t.Fatalf("Create(%s): %v", a.GetName(), err)
		}
	}

	scheduler, err := NewScheduler(ctx, defRepo, engine)
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	defer scheduler.Stop()
	if len(scheduler.entries) != 1 {
		t.Fatalf("entry count = %d, want 1", len(scheduler.entries))
	}
	if _, ok := scheduler.entries[automationID("ws1", "enabled")]; !ok {
		t.Fatal("enabled schedule automation was not registered")
	}
}

func TestSchedulerRescheduleAndUnregister(t *testing.T) {
	ctx := context.Background()
	defRepo := NewMemoryDefinitionRepo()
	scheduler, err := NewScheduler(ctx, defRepo, NewEngine(defRepo, NewMemoryRunRepo(), NewMemoryStepRunRepo(), EngineOptions{}))
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	defer scheduler.Stop()

	a := scheduleAutomation("daily", true)
	if err := scheduler.Reschedule(a); err != nil {
		t.Fatalf("Reschedule enabled: %v", err)
	}
	if len(scheduler.entries) != 1 {
		t.Fatalf("entry count after enable = %d, want 1", len(scheduler.entries))
	}
	a.Enabled = false
	if err := scheduler.Reschedule(a); err != nil {
		t.Fatalf("Reschedule disabled: %v", err)
	}
	if len(scheduler.entries) != 0 {
		t.Fatalf("entry count after disable = %d, want 0", len(scheduler.entries))
	}
}

func scheduleAutomation(name string, enabled bool) *agentsv1.Automation {
	return &agentsv1.Automation{
		Name:        name,
		Enabled:     enabled,
		WorkspaceId: "ws1",
		Trigger: &agentsv1.AutomationTrigger{
			Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
			Schedule: &agentsv1.AutomationScheduleTrigger{
				Schedule: "@daily",
				Timezone: "UTC",
			},
		},
		Steps: []*agentsv1.AutomationStep{
			{Name: "noop", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK, CallWebhook: &agentsv1.AutomationCallWebhookStep{Url: "https://example.test"}},
		},
	}
}

func TestSchedulerRefreshesScheduleSavedByAnotherInstance(t *testing.T) {
	repo := NewMemoryDefinitionRepo()
	a := scheduleAutomation("daily", true)
	if err := repo.Create(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	scheduler, err := NewScheduler(t.Context(), repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Stop()

	key := automationID(a.GetWorkspaceId(), a.GetName())
	original := scheduler.entries[key]
	a.Trigger.Schedule.Schedule = "0 12 * * *"
	if err := repo.Update(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.refreshSchedules(t.Context()); err != nil {
		t.Fatal(err)
	}
	updated := scheduler.entries[key]
	if updated.id == original.id || updated.config.expression != a.Trigger.Schedule.Schedule {
		t.Fatalf("scheduler entry = %+v, original = %+v", updated, original)
	}
	if err := scheduler.refreshSchedules(t.Context()); err != nil {
		t.Fatal(err)
	}
	if scheduler.entries[key] != updated {
		t.Fatal("refresh replaced an unchanged schedule")
	}
	if _, err := repo.Delete(t.Context(), a.GetWorkspaceId(), a.GetName()); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.refreshSchedules(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := scheduler.entries[key]; ok {
		t.Fatal("scheduler retained a deleted automation")
	}
}
